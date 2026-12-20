// file_path: apiserver/common/authn.go
//
// Aggregated API(/apis/*) 요청의 신원 검증. 이 서버는 X-Remote-User 헤더를
// 신원으로 쓰는데, 그 헤더는 kube-apiserver 가 requestheader CA 로 서명된
// front-proxy-client 인증서로 접속했을 때만 신뢰할 수 있다.
//
// ⚠ 웹훅(/mutate,/validate) 은 kube-apiserver 가 클라이언트 인증서를 보내지
// 않으므로 이 미들웨어로 감싸면 안 된다 — 감싸면 웹훅이 죽고 failurePolicy:Fail
// 때문에 클러스터 전역 Namespace 작업이 멈춘다.
package common

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/klog/v2"
)

const (
	authCMNamespace    = "kube-system"
	authCMName         = "extension-apiserver-authentication"
	requestheaderCAKey = "requestheader-client-ca-file"
)

// ProxyAuthConfig 는 front-proxy 클라이언트 인증서 검증에 필요한 재료다.
type ProxyAuthConfig struct {
	CAPool       *x509.CertPool
	AllowedNames map[string]struct{} // 허용 CN (requestheader-allowed-names)
}

// LoadProxyAuth 는 extension-apiserver-authentication CM 에서 requestheader CA 와
// 허용 CN 목록을 읽어 구성한다. 차트가 kubemosaic-auth-reader RoleBinding 으로
// 이 CM 읽기 권한을 이미 부여해 뒀다.
func LoadProxyAuth(ctx context.Context, cs kubernetes.Interface) (*ProxyAuthConfig, error) {
	cm, err := cs.CoreV1().ConfigMaps(authCMNamespace).Get(ctx, authCMName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("read %s/%s: %w", authCMNamespace, authCMName, err)
	}

	caPEM := cm.Data[requestheaderCAKey]
	if caPEM == "" {
		return nil, fmt.Errorf("%s 에 %s 가 비어 있음", authCMName, requestheaderCAKey)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(caPEM)) {
		return nil, fmt.Errorf("%s 의 CA PEM 파싱 실패", requestheaderCAKey)
	}

	// requestheader-allowed-names 는 JSON 배열 문자열(예: ["front-proxy-client"]).
	// 빈 배열/키 부재는 "CN 제한 없음"을 뜻하지만, 여기서는 보안상 그 경우를
	// 허용하지 않고 호출측이 처리하도록 빈 맵으로 둔다.
	allowed := map[string]struct{}{}
	for _, n := range parseAllowedNames(cm.Data["requestheader-allowed-names"]) {
		allowed[n] = struct{}{}
	}

	klog.Infof("[AUTHN] proxy-client 검증 활성화: 허용 CN=%v", keysOf(allowed))
	return &ProxyAuthConfig{CAPool: pool, AllowedNames: allowed}, nil
}

// RequireProxyClient 는 /apis/* 핸들러를 감싸 front-proxy-client 인증서를 강제한다.
//   - cfg == nil (CA 로드 실패): 503 fail-closed. 인증 근거가 없으면 신원을 믿을
//     수 없으므로 신규 요청을 거부한다. 웹훅은 이 미들웨어를 안 거치므로 생존.
//   - 검증된 peer 인증서 없음 → 401
//   - CN 이 허용 목록에 없음 → 401
func RequireProxyClient(next http.Handler, cfg *ProxyAuthConfig) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cfg == nil {
			klog.Warningf("[AUTHN] proxy-client 설정 없음 — /apis/* 차단(503): %s", r.URL.Path)
			WriteError(w, http.StatusServiceUnavailable, "authentication not configured")
			return
		}

		// TLS.VerifiedChains 는 ClientCAs 로 검증에 성공한 체인만 채워진다.
		// ClientAuth=VerifyClientCertIfGiven 이므로 인증서가 없거나 검증 실패면 비어 있다.
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			klog.Warningf("[AUTHN] 미검증 클라이언트 인증서로 /apis/* 접근 거부: path=%s remote=%s", r.URL.Path, r.RemoteAddr)
			WriteError(w, http.StatusUnauthorized, "client certificate required")
			return
		}

		cn := r.TLS.VerifiedChains[0][0].Subject.CommonName
		if _, ok := cfg.AllowedNames[cn]; !ok {
			klog.Warningf("[AUTHN] 허용되지 않은 CN=%q 로 /apis/* 접근 거부: path=%s", cn, r.URL.Path)
			WriteError(w, http.StatusUnauthorized, "client certificate not authorized")
			return
		}

		next.ServeHTTP(w, r)
	})
}

// parseAllowedNames 는 requestheader-allowed-names 값(JSON 배열 문자열)을 파싱한다.
// 값이 없거나 파싱 실패면 빈 슬라이스를 반환한다(= 허용 CN 없음 = 전부 거부).
func parseAllowedNames(raw string) []string {
	if raw == "" {
		return nil
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		klog.Warningf("[AUTHN] requestheader-allowed-names 파싱 실패(%q): %v", raw, err)
		return nil
	}
	return names
}

func keysOf(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
