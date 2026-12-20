// file_path: apiserver/namespace/handler.go
package namespace

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	platformv1 "github.com/icurfer/kubemosaic/api/v1"
	"github.com/icurfer/kubemosaic/apiserver/common"
	"github.com/icurfer/kubemosaic/pkg/kube"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
)

// logNotFound 는 "네임스페이스 없음"을 상황에 맞는 레벨로 기록한다.
// 존재하지 않는 리소스 조회는 정상적인 클라이언트 요청(404)이지 서버 오류가 아니다.
// 이걸 Error 로 찍으면 로그가 붉게 물들어 진짜 오류가 묻힌다.
func logNotFound(op, name, user string, err error) {
	if apierrors.IsNotFound(err) {
		klog.Warningf("[%s] namespace %s not found: user=%s", op, name, user)
		return
	}
	// NotFound 가 아닌데 여기 왔다면 진짜 서버측 문제다 (권한/연결 등)
	klog.Errorf("[%s] namespace %s lookup failed: user=%s error=%v", op, name, user, err)
}

// maxRequestBody: 요청 본문 상한. io.ReadAll 이 무제한이면 인증된 사용자가 거대한
// body 로 서버 메모리를 밀어올려 OOMKill 시킬 수 있고, 이 파드가 죽으면
// failurePolicy: Fail 웹훅 때문에 클러스터 전역 Namespace 작업이 막힌다.
// UserNamespace 는 라벨/어노테이션 몇 개짜리라 1MiB 면 충분히 넉넉하다.
const maxRequestBody = 1 << 20 // 1 MiB

type Handler struct {
	kube *kube.Client
	hub  *WatchHub // nil 이면 실시간 스트리밍 없이 연결만 유지 (구버전 동작)
}

// toUserNamespace 는 corev1.Namespace 를 UserNamespace 응답 오브젝트로 변환한다.
// UID/ResourceVersion 은 생략하면 안 된다 — 없으면 kubectl 의 삭제 대기 informer 가
// watch 를 이어받지 못해 백오프 없이 재접속을 반복한다 (삭제 1회당 ~30회).
func toUserNamespace(ns *corev1.Namespace) platformv1.UserNamespace {
	return platformv1.UserNamespace{
		TypeMeta: metav1.TypeMeta{
			Kind:       "UserNamespace",
			APIVersion: platformv1.GroupName + "/" + platformv1.Version,
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:              ns.Name,
			UID:               ns.UID,
			ResourceVersion:   ns.ResourceVersion,
			CreationTimestamp: ns.CreationTimestamp,
			Labels:            ns.Labels,
			Annotations:       ns.Annotations,
		},
		Status: platformv1.UserNamespaceStatus{
			Phase: string(ns.Status.Phase),
		},
	}
}

func NewHandler(k *kube.Client, hub *WatchHub) http.Handler {
	return &Handler{kube: k, hub: hub}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user := common.RemoteUser(r)
	clientIP := getClientIP(r)

	if user == "" {
		klog.Warningf("[AUTH] unauthenticated request from %s", clientIP)
		common.WriteError(w, http.StatusUnauthorized, "unauthenticated")
		return
	}

	klog.Infof("[ACCESS] %s %s | user=%s ip=%s", r.Method, r.URL.Path, user, clientIP)

	// watch 요청 처리
	if common.IsWatch(r) {
		h.handleWatch(w, r)
		return
	}

	// if common.IsWatch(r) {
	// 	common.WriteError(w, http.StatusMethodNotAllowed, "watch not supported")
	// 	return
	// }

	// URL에서 리소스 이름 추출
	name := extractNameFromPath(r.URL.Path)

	switch r.Method {
	case http.MethodGet:
		if name == "" || name == "usernamespaces" {
			h.handleList(w, r, user)
		} else {
			h.handleGet(w, r, user, name)
		}
	case http.MethodPost:
		h.handleCreate(w, r, user)
	case http.MethodDelete:
		h.handleDelete(w, r, user, name)
	case http.MethodPut:
		h.handleUpdate(w, r, user, name)
	case http.MethodPatch:
		h.handlePatch(w, r, user, name)
	default:
		common.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleWatch: watch 요청 처리.
// 두 경로가 있다:
//  1. 합성 DELETED 빠른 경로 — fieldSelector 대상이 없거나/Terminating/비소유자면
//     즉시 DELETED 하나를 보낸다. kubectl delete uns 의 삭제 대기가 종료를 몇 초씩
//     기다리지 않는 UX 와 비소유자 메타데이터 은닉이 여기 걸려 있다.
//  2. 실시간 스트리밍 — 그 외에는 WatchHub 구독으로 informer 이벤트를
//     가시성 필터(visible)를 거쳐 흘린다.
func (h *Handler) handleWatch(w http.ResponseWriter, r *http.Request) {
	user := common.RemoteUser(r)
	isAdmin := common.IsClusterAdmin(user, common.RemoteGroups(r))
	normalizedUser := common.NormalizeUsername(user)

	// watch 는 응답을 열어둔 채 장시간 유지된다. http.Server 의 ReadTimeout 이
	// 이 연결의 read deadline 을 걸어두므로 해제하지 않으면 그 시각에 끊긴다.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})

	// 실제 apiserver 처럼 timeoutSeconds 에 스트림을 닫는다. 클라이언트는
	// 그 시각에 재-list/재-watch 로 이어간다.
	ctx := r.Context()
	if ts := r.URL.Query().Get("timeoutSeconds"); ts != "" {
		if sec, err := strconv.ParseInt(ts, 10, 64); err == nil && sec > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, time.Duration(sec)*time.Second)
			defer cancel()
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Transfer-Encoding", "chunked")
	w.WriteHeader(http.StatusOK)

	flusher, ok := w.(http.Flusher)
	if !ok {
		return
	}
	flusher.Flush()

	sendEvent := func(evType string, obj interface{}) {
		event := map[string]interface{}{"type": evType, "object": obj}
		if data, err := json.Marshal(event); err == nil {
			w.Write(data)
			w.Write([]byte("\n"))
			flusher.Flush()
		}
	}
	// kubectl get -w 는 as=Table 을 요구한다. 원래 오브젝트를 보내면 표시하지
	// 못하므로 요청 형식에 맞춰 1행짜리 Table 이벤트로 보낸다.
	wantsTable := common.WantsTable(r)
	sendNamespace := func(evType string, ns *corev1.Namespace) {
		if wantsTable {
			sendEvent(evType, BuildNamespacesTable([]NamespaceRow{{
				Name:        ns.Name,
				Status:      string(ns.Status.Phase),
				Age:         ns.CreationTimestamp,
				Labels:      ns.Labels,
				Annotations: ns.Annotations,
			}}))
			return
		}
		sendEvent(evType, toUserNamespace(ns))
	}

	// fieldSelector에서 리소스 이름 추출 (metadata.name=xxx)
	fieldSelector := r.URL.Query().Get("fieldSelector")
	var targetName string
	if strings.HasPrefix(fieldSelector, "metadata.name=") {
		targetName = strings.TrimPrefix(fieldSelector, "metadata.name=")
	}

	// 특정 리소스에 대한 watch인 경우: 합성 DELETED 빠른 경로
	if targetName != "" {
		// 리소스 존재 여부 확인
		ns, err := h.kube.GetNamespace(ctx, targetName)

		// DELETED 이벤트를 보내야 하는 조건:
		// 1. 네임스페이스가 없거나 (err != nil)
		// 2. 소유자가 아니거나 (admin 은 우회)
		// 3. Terminating 상태인 경우 (삭제 진행 중)
		shouldSendDeleted := err != nil ||
			(!isAdmin && ns.Labels["live-user"] != normalizedUser) ||
			ns.Status.Phase == corev1.NamespaceTerminating

		if shouldSendDeleted {
			// 소유자(또는 admin)에게는 UID/ResourceVersion 을 포함한 실제 오브젝트를
			// 보낸다 — 없으면 kubectl informer 가 이벤트를 이어받지 못해 재접속을
			// 반복한다. 비소유자에게는 메타데이터를 노출하지 않도록 이름만 보낸다.
			if err == nil && (isAdmin || ns.Labels["live-user"] == normalizedUser) {
				sendNamespace("DELETED", ns)
			} else {
				sendEvent("DELETED", map[string]interface{}{
					"apiVersion": platformv1.GroupName + "/" + platformv1.Version,
					"kind":       "UserNamespace",
					"metadata": map[string]interface{}{
						"name": targetName,
					},
				})
			}
			// 이벤트를 보낸 뒤에도 스트림을 닫지 않는다. 실제 apiserver 는 watch 를
			// 타임아웃/클라이언트 종료까지 열어두며, 서버가 먼저 닫으면 kubectl 의
			// reflector 가 백오프 없이 즉시 재-watch 해 teardown 까지 초당 수백 회
			// 재접속한다 (kubectl delete uns 1회당 ~30 요청 burst 실측).
			<-ctx.Done()
			return
		}
	}

	// 실시간 스트리밍: informer 이벤트를 가시성 필터를 거쳐 흘린다
	if h.hub == nil {
		<-ctx.Done()
		return
	}
	ch := h.hub.Subscribe()
	defer h.hub.Unsubscribe(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case e, chOpen := <-ch:
			if !chOpen {
				return // 허브가 느린 구독자로 판정해 끊음 → 클라이언트가 재접속
			}
			if targetName != "" && e.NS.Name != targetName {
				continue
			}
			switch {
			case visible(e.NS, isAdmin, normalizedUser):
				sendNamespace(e.Type, e.NS)
			case e.Type == "MODIFIED" && visible(e.Old, isAdmin, normalizedUser):
				// 라벨 변경으로 시야에서 벗어남(소유권 이탈) → 이 구독자에게는 삭제
				sendNamespace("DELETED", e.NS)
			}
		}
	}
}

// ─────────────────────────────────────────────────────────────────
// GET (List) - 사용자 소유 네임스페이스 목록
// ─────────────────────────────────────────────────────────────────
func (h *Handler) handleList(w http.ResponseWriter, r *http.Request, user string) {
	list, err := h.kube.ListNamespaces(r.Context())
	if err != nil {
		klog.Errorf("[LIST] failed to list namespaces: user=%s error=%v", user, err)
		common.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	normalizedUser := common.NormalizeUsername(user)
	var owned []corev1.Namespace
	if common.IsClusterAdmin(user, common.RemoteGroups(r)) {
		owned = FilterSystem(list.Items)
	} else {
		owned = FilterByOwner(list.Items, normalizedUser)
	}

	klog.Infof("[LIST] returned %d namespaces: user=%s (normalized=%s)", len(owned), user, normalizedUser)

	// kubectl Table 요청 처리
	if common.WantsTable(r) {
		rows := []NamespaceRow{}
		for _, ns := range owned {
			rows = append(rows, NamespaceRow{
				Name:        ns.Name,
				Status:      string(ns.Status.Phase),
				Age:         ns.CreationTimestamp,
				Labels:      ns.Labels,
				Annotations: ns.Annotations,
			})
		}
		common.WriteJSON(w, BuildNamespacesTable(rows))
		return
	}

	// Kubernetes-native List object
	resp := &platformv1.UserNamespaceList{
		TypeMeta: metav1.TypeMeta{
			Kind:       "UserNamespaceList",
			APIVersion: platformv1.GroupName + "/" + platformv1.Version,
		},
		ListMeta: metav1.ListMeta{
			ResourceVersion: list.ResourceVersion,
		},
	}

	for i := range owned {
		resp.Items = append(resp.Items, toUserNamespace(&owned[i]))
	}

	common.WriteJSON(w, resp)
}

// ─────────────────────────────────────────────────────────────────
// GET (Single) - 개별 네임스페이스 조회 (describe용)
// ─────────────────────────────────────────────────────────────────
func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request, user string, name string) {
	ns, err := h.kube.GetNamespace(r.Context(), name)
	if err != nil {
		logNotFound("GET", name, user, err)
		common.WriteError(w, http.StatusNotFound, "namespace not found")
		return
	}

	// 소유자 검증 (admin 우회)
	normalizedUser := common.NormalizeUsername(user)
	if !common.IsClusterAdmin(user, common.RemoteGroups(r)) && ns.Labels["live-user"] != normalizedUser {
		klog.Warningf("[GET] forbidden: namespace=%s user=%s (normalized=%s) owner=%s", name, user, normalizedUser, ns.Labels["live-user"])
		common.WriteError(w, http.StatusForbidden, "forbidden: not owner of this namespace")
		return
	}

	klog.Infof("[GET] namespace=%s user=%s (normalized=%s)", name, user, normalizedUser)

	// kubectl Table 요청 처리
	if common.WantsTable(r) {
		rows := []NamespaceRow{{
			Name:        ns.Name,
			Status:      string(ns.Status.Phase),
			Age:         ns.CreationTimestamp,
			Labels:      ns.Labels,
			Annotations: ns.Annotations,
		}}
		common.WriteJSON(w, BuildNamespacesTable(rows))
		return
	}

	resp := toUserNamespace(ns)
	common.WriteJSON(w, &resp)
}

// ─────────────────────────────────────────────────────────────────
// POST (Create) - 네임스페이스 생성
// ─────────────────────────────────────────────────────────────────
func (h *Handler) handleCreate(w http.ResponseWriter, r *http.Request, user string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		common.WriteError(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	var uns platformv1.UserNamespace
	if err := json.Unmarshal(body, &uns); err != nil {
		common.WriteError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	if uns.Name == "" {
		common.WriteError(w, http.StatusBadRequest, "metadata.name is required")
		return
	}

	normalizedUser := common.NormalizeUsername(user)
	isAdmin := common.IsClusterAdmin(user, common.RemoteGroups(r))

	// 실제 Namespace 생성
	// admin/시스템 계정 호출이면 mutate webhook 과 일관되게 소유자 라벨을 강제하지 않는다.
	labels := map[string]string{}
	if !isAdmin {
		labels["live-user"] = normalizedUser
		labels["project-name"] = uns.Name
	}
	for k, v := range uns.Labels { // 사용자가 추가 라벨을 지정한 경우 병합
		if isAdmin || (k != "live-user" && k != "project-name") { // 일반 사용자는 보호 라벨 덮어쓰기 방지
			labels[k] = v
		}
	}

	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name:        uns.Name,
			Labels:      labels,
			Annotations: uns.Annotations,
		},
	}

	created, err := h.kube.CreateNamespace(r.Context(), ns)
	if err != nil {
		klog.Errorf("[CREATE] failed to create namespace %s: user=%s (normalized=%s) error=%v", uns.Name, user, normalizedUser, err)
		common.WriteError(w, http.StatusConflict, err.Error())
		return
	}

	klog.Infof("[CREATE] namespace=%s user=%s (normalized=%s) labels=%v", uns.Name, user, normalizedUser, created.Labels)

	resp := toUserNamespace(created)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	common.WriteJSON(w, &resp)
}

// ─────────────────────────────────────────────────────────────────
// DELETE - 소유한 네임스페이스 삭제
// ─────────────────────────────────────────────────────────────────
func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request, user string, name string) {
	if name == "" || name == "usernamespaces" {
		common.WriteError(w, http.StatusBadRequest, "namespace name required")
		return
	}

	ns, err := h.kube.GetNamespace(r.Context(), name)
	if err != nil {
		logNotFound("DELETE", name, user, err)
		common.WriteError(w, http.StatusNotFound, "namespace not found")
		return
	}

	// 소유자 검증 (admin 우회)
	normalizedUser := common.NormalizeUsername(user)
	if !common.IsClusterAdmin(user, common.RemoteGroups(r)) && ns.Labels["live-user"] != normalizedUser {
		klog.Warningf("[DELETE] forbidden: namespace=%s user=%s (normalized=%s) owner=%s", name, user, normalizedUser, ns.Labels["live-user"])
		common.WriteError(w, http.StatusForbidden, "forbidden: not owner of this namespace")
		return
	}

	if err := h.kube.DeleteNamespace(r.Context(), name); err != nil {
		klog.Errorf("[DELETE] failed to delete namespace %s: user=%s (normalized=%s) error=%v", name, user, normalizedUser, err)
		common.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	klog.Infof("[DELETE] namespace=%s user=%s (normalized=%s)", name, user, normalizedUser)

	common.WriteJSON(w, &metav1.Status{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Status",
			APIVersion: "v1",
		},
		Status:  metav1.StatusSuccess,
		Message: "namespace \"" + name + "\" deleted",
	})
}

// ─────────────────────────────────────────────────────────────────
// PUT (Update) - 소유한 네임스페이스 수정 (edit용)
// ─────────────────────────────────────────────────────────────────
func (h *Handler) handleUpdate(w http.ResponseWriter, r *http.Request, user string, name string) {
	if name == "" || name == "usernamespaces" {
		common.WriteError(w, http.StatusBadRequest, "namespace name required")
		return
	}

	// 기존 네임스페이스 조회
	existing, err := h.kube.GetNamespace(r.Context(), name)
	if err != nil {
		logNotFound("UPDATE", name, user, err)
		common.WriteError(w, http.StatusNotFound, "namespace not found")
		return
	}

	// 소유자 검증 (admin 우회)
	normalizedUser := common.NormalizeUsername(user)
	if !common.IsClusterAdmin(user, common.RemoteGroups(r)) && existing.Labels["live-user"] != normalizedUser {
		klog.Warningf("[UPDATE] forbidden: namespace=%s user=%s (normalized=%s) owner=%s", name, user, normalizedUser, existing.Labels["live-user"])
		common.WriteError(w, http.StatusForbidden, "forbidden: not owner of this namespace")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		common.WriteError(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	var uns platformv1.UserNamespace
	if err := json.Unmarshal(body, &uns); err != nil {
		common.WriteError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	// 라벨/어노테이션 업데이트 (보호된 라벨 유지)
	if uns.Labels != nil {
		for k, v := range uns.Labels {
			if k != "live-user" && k != "project-name" {
				existing.Labels[k] = v
			}
		}
	}
	if uns.Annotations != nil {
		if existing.Annotations == nil {
			existing.Annotations = make(map[string]string)
		}
		for k, v := range uns.Annotations {
			existing.Annotations[k] = v
		}
	}

	updated, err := h.kube.UpdateNamespace(r.Context(), existing)
	if err != nil {
		klog.Errorf("[UPDATE] failed to update namespace %s: user=%s (normalized=%s) error=%v", name, user, normalizedUser, err)
		common.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	klog.Infof("[UPDATE] namespace=%s user=%s (normalized=%s) labels=%v", name, user, normalizedUser, updated.Labels)

	resp := &platformv1.UserNamespace{
		TypeMeta: metav1.TypeMeta{
			Kind:       "UserNamespace",
			APIVersion: platformv1.GroupName + "/" + platformv1.Version,
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:              updated.Name,
			CreationTimestamp: updated.CreationTimestamp,
			Labels:            updated.Labels,
			Annotations:       updated.Annotations,
		},
		Status: platformv1.UserNamespaceStatus{
			Phase: string(updated.Status.Phase),
		},
	}

	common.WriteJSON(w, resp)
}

// ─────────────────────────────────────────────────────────────────
// PATCH - 소유한 네임스페이스 부분 수정
// ─────────────────────────────────────────────────────────────────
func (h *Handler) handlePatch(w http.ResponseWriter, r *http.Request, user string, name string) {
	// PATCH는 PUT과 동일하게 처리 (간단한 구현)
	h.handleUpdate(w, r, user, name)
}

// ─────────────────────────────────────────────────────────────────
// Helper
// ─────────────────────────────────────────────────────────────────
func extractNameFromPath(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

// getClientIP extracts the client IP address from the request
// Checks X-Forwarded-For, X-Real-IP headers first (for proxy/load balancer)
// Falls back to RemoteAddr if headers are not present
func getClientIP(r *http.Request) string {
	// X-Forwarded-For: client, proxy1, proxy2
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		ips := strings.Split(xff, ",")
		if len(ips) > 0 {
			return strings.TrimSpace(ips[0])
		}
	}

	// X-Real-IP: single IP
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}

	// RemoteAddr: IP:Port
	addr := r.RemoteAddr
	if idx := strings.LastIndex(addr, ":"); idx != -1 {
		return addr[:idx]
	}
	return addr
}
