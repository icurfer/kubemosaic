// file_path: controller/namespace/admission.go
package namespace

import (
	"encoding/json"
	"net/http"

	"github.com/icurfer/kubemosaic/apiserver/common"

	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
)

// Mutating: Namespace CREATE → live-user, project-name 라벨 자동 주입
func HandleMutateNamespace(w http.ResponseWriter, r *http.Request) {
	var review admissionv1.AdmissionReview
	if err := json.NewDecoder(r.Body).Decode(&review); err != nil {
		http.Error(w, "invalid admission review: "+err.Error(), http.StatusBadRequest)
		return
	}

	req := review.Request
	if req == nil {
		http.Error(w, "admission request is nil", http.StatusBadRequest)
		return
	}
	if req.Kind.Kind != "Namespace" {
		writeAllow(w, req.UID)
		return
	}

	var ns corev1.Namespace
	if err := json.Unmarshal(req.Object.Raw, &ns); err != nil {
		writeDeny(w, req.UID, "failed to unmarshal namespace: "+err.Error())
		return
	}

	var patches []map[string]any

	// 시스템 계정 및 클러스터 관리자(kubernetes-admin, system:masters)는 라벨 주입 제외
	// SA(kubemosaic 발급 사용자) 계정으로 생성한 NS 만 live-user/project-name 라벨링 대상
	if common.IsClusterAdmin(req.UserInfo.Username, req.UserInfo.Groups) {
		writeAllow(w, req.UID)
		return
	}

	// ✅ username 정규화 (라벨 값으로 사용 가능하게)
	normalizedUser := common.NormalizeUsername(req.UserInfo.Username)

	// labels가 nil이면 전체 labels 객체 생성
	if ns.Labels == nil {
		patches = append(patches, map[string]any{
			"op":   "add",
			"path": "/metadata/labels",
			"value": map[string]string{
				"live-user":    normalizedUser,
				"project-name": ns.Name,
			},
		})
		writePatch(w, req.UID, patches)
		return
	}

	// live-user 없으면 추가
	if ns.Labels["live-user"] == "" {
		patches = append(patches, map[string]any{
			"op":    "add",
			"path":  "/metadata/labels/live-user",
			"value": normalizedUser,
		})
	}

	// project-name 없으면 추가
	if ns.Labels["project-name"] == "" {
		patches = append(patches, map[string]any{
			"op":    "add",
			"path":  "/metadata/labels/project-name",
			"value": ns.Name,
		})
	}

	if len(patches) > 0 {
		writePatch(w, req.UID, patches)
		return
	}

	writeAllow(w, req.UID)
}

// Validating: DELETE/UPDATE 시 권한 검증
// - DELETE: admin만 직접 삭제 가능, 일반 사용자는 uns(UserNamespace) 통해 삭제
// - UPDATE: 소유자만 수정 가능
func HandleValidateNamespace(w http.ResponseWriter, r *http.Request) {
	var review admissionv1.AdmissionReview
	if err := json.NewDecoder(r.Body).Decode(&review); err != nil {
		http.Error(w, "invalid admission review: "+err.Error(), http.StatusBadRequest)
		return
	}

	req := review.Request
	if req == nil {
		http.Error(w, "admission request is nil", http.StatusBadRequest)
		return
	}
	if req.Kind.Kind != "Namespace" {
		writeAllow(w, req.UID)
		return
	}

	// ✅ 클러스터 관리자 및 시스템 계정은 모든 작업 허용
	if common.IsClusterAdmin(req.UserInfo.Username, req.UserInfo.Groups) {
		writeAllow(w, req.UID)
		return
	}

	// ✅ username 정규화
	normalizedUser := common.NormalizeUsername(req.UserInfo.Username)

	if req.Operation == admissionv1.Delete {
		var ns corev1.Namespace
		if err := json.Unmarshal(req.OldObject.Raw, &ns); err != nil {
			writeDeny(w, req.UID, "failed to unmarshal namespace: "+err.Error())
			return
		}

		if IsProtectedNamespace(ns.Name) {
			writeDeny(w, req.UID, "protected namespace")
			return
		}

		// ✅ 일반 사용자는 ns 직접 삭제 불가 → uns 사용 안내
		// (admin이 아닌 경우 여기까지 도달)
		writeDeny(w, req.UID, "forbidden: use 'kubectl delete uns <name>' to delete your namespace")
		return
	}

	if req.Operation == admissionv1.Update {
		var ns corev1.Namespace
		if err := json.Unmarshal(req.OldObject.Raw, &ns); err != nil {
			writeDeny(w, req.UID, "failed to unmarshal namespace: "+err.Error())
			return
		}

		if IsProtectedNamespace(ns.Name) {
			writeDeny(w, req.UID, "protected namespace")
			return
		}

		// ✅ 소유자 라벨이 없는 네임스페이스는 owner 검사 대상이 아니다.
		// admin/시스템 계정이 만든 NS 에는 mutating webhook 이 live-user 를 주입하지 않으므로
		// (HandleMutateNamespace 의 IsClusterAdmin 조기 반환), 라벨 부재 = "테넌트 소유 아님" 이다.
		// 라벨 없는 네임스페이스는 범위가 제한된 시스템 오퍼레이터가 관리할 수 있다.
		// 테넌트는 ClusterRole `kubemosaic-user` 상 namespaces verb 가 create 뿐이라
		// 이 경로로 남의 NS 를 건드릴 수 없다.
		if ns.Labels["live-user"] == "" {
			writeAllow(w, req.UID)
			return
		}

		if ns.Labels["live-user"] != normalizedUser {
			klog.Warningf("[ADMISSION] deny update ns=%s user=%s owner=%s reason=not-owner",
				ns.Name, req.UserInfo.Username, ns.Labels["live-user"])
			writeDeny(w, req.UID, "forbidden: not owner")
			return
		}
	}

	writeAllow(w, req.UID)
}

// 클러스터 관리자/시스템 계정 판정은 apiserver/common/auth.go 의
// IsClusterAdmin / IsSystemAccount 로 통합.

// ─────────────────────────────────────────────────────────────────
// Response 헬퍼 함수
// ─────────────────────────────────────────────────────────────────

func writeAllow(w http.ResponseWriter, uid types.UID) {
	_ = json.NewEncoder(w).Encode(admissionv1.AdmissionReview{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "admission.k8s.io/v1",
			Kind:       "AdmissionReview",
		},
		Response: &admissionv1.AdmissionResponse{
			UID:     uid,
			Allowed: true,
		},
	})
}

func writeDeny(w http.ResponseWriter, uid types.UID, msg string) {
	_ = json.NewEncoder(w).Encode(admissionv1.AdmissionReview{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "admission.k8s.io/v1",
			Kind:       "AdmissionReview",
		},
		Response: &admissionv1.AdmissionResponse{
			UID:     uid,
			Allowed: false,
			Result: &metav1.Status{
				Message: msg,
			},
		},
	})
}

func writePatch(w http.ResponseWriter, uid types.UID, patch []map[string]any) {
	pt := admissionv1.PatchTypeJSONPatch
	b, _ := json.Marshal(patch)

	_ = json.NewEncoder(w).Encode(admissionv1.AdmissionReview{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "admission.k8s.io/v1",
			Kind:       "AdmissionReview",
		},
		Response: &admissionv1.AdmissionResponse{
			UID:       uid,
			Allowed:   true,
			PatchType: &pt,
			Patch:     b,
		},
	})
}
