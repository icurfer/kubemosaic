// file_path: cmd/server/main.go
package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	platformv1 "github.com/icurfer/kubemosaic/api/v1"
	"github.com/icurfer/kubemosaic/apiserver/common"
	nsapi "github.com/icurfer/kubemosaic/apiserver/namespace"
	nodeapi "github.com/icurfer/kubemosaic/apiserver/node"
	nsctl "github.com/icurfer/kubemosaic/controller/namespace"
	"github.com/icurfer/kubemosaic/pkg/kube"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/klog/v2"
)

// getKubeConfig: in-cluster 우선, 실패 시 kubeconfig 폴백(KUBECONFIG env →
// ~/.kube/config). controller-runtime 의 GetConfig 와 같은 순서 — 그 함수
// 하나 때문에 의존성을 유지할 이유가 없어 v0.3.4 에서 자체 구현으로 교체.
func getKubeConfig() (*rest.Config, error) {
	if cfg, err := rest.InClusterConfig(); err == nil {
		return cfg, nil
	}
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{},
	).ClientConfig()
}

func main() {
	klog.InitFlags(nil)

	// helm pre-delete hook 에서 호출: Webhook 설정만 정리하고 종료
	if len(os.Args) > 1 && os.Args[1] == "cleanup-webhooks" {
		if err := cleanupWebhooks(); err != nil {
			klog.Fatalf("cleanup failed: %v", err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// ------------------------------------------------------------
	// Kubernetes client
	// ------------------------------------------------------------
	cfg, err := getKubeConfig()
	if err != nil {
		klog.Fatalf("load kube config: %v", err)
	}
	kc, err := kube.New(cfg)
	if err != nil {
		klog.Fatal(err)
	}

	// ------------------------------------------------------------
	// 공유 네임스페이스 informer — RBAC 컨트롤러와 uns watch 허브가 하나의
	// LIST+WATCH/캐시를 나눠 쓴다. resync 는 RBAC drift correction 주기이며,
	// 허브는 ResourceVersion 비교로 resync 재통지를 무시한다.
	// ------------------------------------------------------------
	factory := informers.NewSharedInformerFactory(kc.Clientset(), nsctl.ResyncInterval)
	nsInformer := factory.Core().V1().Namespaces().Informer()

	// ------------------------------------------------------------
	// RBAC Controller (background goroutine)
	// ------------------------------------------------------------
	go func() {
		klog.Info("Starting RBAC controller...")
		if err := nsctl.StartRBACController(ctx, kc.Clientset(), nsInformer); err != nil {
			klog.Fatalf("RBAC controller failed: %v", err)
		}
	}()

	// ------------------------------------------------------------
	// Proxy-client 인증: X-Remote-User 헤더는 kube-apiserver 가 requestheader CA 로
	// 서명된 front-proxy-client 인증서로 접속했을 때만 신뢰할 수 있다.
	// 로드 실패해도 fatal 이 아니다 — 서버는 뜨되 /apis/* 만 fail-closed(503)로
	// 막고 웹훅은 살린다. 여기서 죽으면 웹훅도 죽어 클러스터 전역이 멈춘다.
	// ------------------------------------------------------------
	proxyAuth, err := common.LoadProxyAuth(ctx, kc.Clientset())
	if err != nil {
		klog.Errorf("[AUTHN] proxy-client 설정 로드 실패 — /apis/* 는 503 으로 차단됩니다(웹훅은 정상): %v", err)
		proxyAuth = nil
	}

	// ------------------------------------------------------------
	// Combined HTTP Mux
	// ------------------------------------------------------------
	mux := http.NewServeMux()

	// ──────────────────────────────────────────────────────────────
	// 🔹 Aggregated API (discovery + resources) — proxy-client 인증 강제
	// ──────────────────────────────────────────────────────────────
	// uns watch 실시간 스트리밍용 이벤트 허브 (공유 informer 사용)
	watchHub := nsapi.NewWatchHub(nsInformer)
	factory.Start(ctx.Done())

	nsHandler := nsapi.NewHandler(kc, watchHub)
	apisMux := http.NewServeMux()
	apiPath := "/apis/" + platformv1.GroupVersion.String()
	apisMux.HandleFunc(apiPath, handleDiscovery)
	apisMux.Handle(apiPath+"/nodes", nodeapi.NewHandler(kc))
	apisMux.Handle(apiPath+"/workernodes", nodeapi.NewHandler(kc))
	apisMux.Handle(apiPath+"/usernamespaces", nsHandler)
	apisMux.Handle(apiPath+"/usernamespaces/", nsHandler) // 개별 리소스
	// /apis/ 전체를 미들웨어로 감싼다. 위조된 직접 접속은 여기서 401.
	mux.Handle("/apis/", common.RequireProxyClient(apisMux, proxyAuth))

	// ──────────────────────────────────────────────────────────────
	// 🔹 Admission Webhooks — 무인증(kube-apiserver 가 인증서 미제시). 무상태라 안전.
	// ──────────────────────────────────────────────────────────────
	mux.HandleFunc("/mutate-namespace", nsctl.HandleMutateNamespace)
	mux.HandleFunc("/validate-namespace", nsctl.HandleValidateNamespace)

	// ──────────────────────────────────────────────────────────────
	// 🔹 Health & Readiness probes
	// ──────────────────────────────────────────────────────────────
	mux.HandleFunc("/healthz", handleHealth)
	mux.HandleFunc("/readyz", handleHealth)

	// ------------------------------------------------------------
	// HTTPS Server (single port)
	// ------------------------------------------------------------
	port := ":8443"
	if p := os.Getenv("PORT"); p != "" {
		port = ":" + p
	}

	certFile := "/certs/tls.crt"
	keyFile := "/certs/tls.key"
	if c := os.Getenv("TLS_CERT_FILE"); c != "" {
		certFile = c
	}
	if k := os.Getenv("TLS_KEY_FILE"); k != "" {
		keyFile = k
	}

	// 타임아웃이 없으면 Go 기본값은 "무제한"이다 — 느린 연결 하나가 goroutine 을
	// 영구 점유할 수 있다(Slowloris). 이 파드가 죽으면 failurePolicy: Fail 웹훅 때문에
	// 클러스터 전역 Namespace 작업이 막히므로 방어가 필요하다.
	//
	// ⚠ WriteTimeout 은 설정하지 않는다. /usernamespaces?watch=true 는 응답을 열어둔 채
	//   장시간 스트리밍하므로, WriteTimeout 을 걸면 그 시각에 watch 가 끊긴다.
	//   대신 요청 본문은 아래 maxRequestBody 로 크기를 제한한다.
	//   ReadTimeout 도 watch 연결의 read deadline 을 건드리므로 handleWatch 에서
	//   ResponseController 로 해제한다.
	server := &http.Server{
		Addr:              port,
		Handler:           mux,
		TLSConfig:         buildTLSConfig(proxyAuth),
		ReadHeaderTimeout: 10 * time.Second,  // 헤더를 질질 끄는 연결 차단
		ReadTimeout:       30 * time.Second,  // 본문 수신 상한 (webhook timeoutSeconds=5 보다 넉넉)
		IdleTimeout:       120 * time.Second, // keep-alive 유휴 연결 회수
	}

	// Graceful shutdown
	go func() {
		<-ctx.Done()
		klog.Info("Shutting down server...")
		_ = server.Close()
	}()

	klog.Infof("Starting kubeMosaic unified server on %s", port)
	klog.Infof("  - Aggregated API: %s/*", apiPath)
	klog.Infof("  - Mutating Webhook: /mutate-namespace")
	klog.Infof("  - Validating Webhook: /validate-namespace")

	if err := server.ListenAndServeTLS(certFile, keyFile); err != nil && err != http.ErrServerClosed {
		klog.Fatal(err)
	}
}

// buildTLSConfig 는 서버 TLS 설정을 만든다. proxyAuth 가 있으면 클라이언트
// 인증서를 검증하도록 ClientCAs 를 단다. ClientAuth 는 VerifyClientCertIfGiven —
// RequireAndVerify 가 아니다. 웹훅 호출은 인증서 없이 오므로 handshake 자체는
// 통과시키고, /apis/* 경로에서만 RequireProxyClient 미들웨어가 인증서 유무를
// 강제한다. (포트 전체에 인증서를 강제하면 웹훅이 죽어 클러스터 전역이 멈춘다.)
func buildTLSConfig(proxyAuth *common.ProxyAuthConfig) *tls.Config {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if proxyAuth != nil {
		cfg.ClientCAs = proxyAuth.CAPool
		cfg.ClientAuth = tls.VerifyClientCertIfGiven
	}
	return cfg
}

func handleDiscovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `{
  "kind": "APIResourceList",
  "apiVersion": "v1",
  "groupVersion": "%s",
  "resources": [
    {
      "name": "workernodes",
      "singularName": "workernode",
      "shortNames": ["wno"],
      "namespaced": false,
      "kind": "WorkerNode",
      "verbs": ["get", "list"]
    },
    {
      "name": "usernamespaces",
      "singularName": "usernamespace",
      "shortNames": ["uns"],
      "namespaced": false,
      "kind": "UserNamespace",
      "verbs": ["get", "list", "watch", "create", "delete", "update", "patch"]
    }
  ]
}`, platformv1.GroupVersion.String())
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// cleanupWebhooks: helm uninstall 의 pre-delete hook 에서 사용.
// Mutating/Validating WebhookConfiguration 을 먼저 제거하여, 서버 Pod 이
// 사라진 뒤 Namespace 작업 전체가 블록되는 deadlock 을 방지한다.
func cleanupWebhooks() error {
	cfg, err := getKubeConfig()
	if err != nil {
		return fmt.Errorf("load kube config: %w", err)
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return err
	}
	ctx := context.Background()
	name := "kubemosaic"

	if err := cs.AdmissionregistrationV1().
		MutatingWebhookConfigurations().
		Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete mutatingwebhookconfiguration %q: %w", name, err)
	}
	klog.Infof("deleted MutatingWebhookConfiguration %q", name)

	if err := cs.AdmissionregistrationV1().
		ValidatingWebhookConfigurations().
		Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete validatingwebhookconfiguration %q: %w", name, err)
	}
	klog.Infof("deleted ValidatingWebhookConfiguration %q", name)

	return nil
}
