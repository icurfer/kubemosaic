// file_path: controller/namespace/admission_test.go
//
// Validating Webhook 의 판정을 고정한다.
//
// 이 파일의 핵심은 TestValidate_Update 의 "라벨 없는 NS 는 통과" 케이스다.
// 시스템 오퍼레이터의 네임스페이스 수정 동작을 검증한다.
package namespace

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	admissionv1 "k8s.io/api/admission/v1"
	authnv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// newReview 는 AdmissionReview 요청 본문을 만든다.
// oldObj 는 DELETE/UPDATE 분기가 읽는 req.OldObject 에 들어간다.
func newReview(t *testing.T, op admissionv1.Operation, user string, groups []string, ns *corev1.Namespace) *bytes.Reader {
	t.Helper()
	raw, err := json.Marshal(ns)
	if err != nil {
		t.Fatalf("marshal namespace: %v", err)
	}
	review := admissionv1.AdmissionReview{
		TypeMeta: metav1.TypeMeta{APIVersion: "admission.k8s.io/v1", Kind: "AdmissionReview"},
		Request: &admissionv1.AdmissionRequest{
			UID:       "test-uid",
			Kind:      metav1.GroupVersionKind{Kind: "Namespace", Version: "v1"},
			Operation: op,
			UserInfo:  authnv1.UserInfo{Username: user, Groups: groups},
			OldObject: runtime.RawExtension{Raw: raw},
			Object:    runtime.RawExtension{Raw: raw},
		},
	}
	body, err := json.Marshal(review)
	if err != nil {
		t.Fatalf("marshal review: %v", err)
	}
	return bytes.NewReader(body)
}

// call 은 핸들러를 호출하고 (allowed, message) 를 돌려준다.
func call(t *testing.T, h http.HandlerFunc, body *bytes.Reader) (bool, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, "/validate-namespace", body))

	var out admissionv1.AdmissionReview
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v (raw=%s)", err, rec.Body.String())
	}
	if out.Response == nil {
		t.Fatalf("response is nil (raw=%s)", rec.Body.String())
	}
	msg := ""
	if out.Response.Result != nil {
		msg = out.Response.Result.Message
	}
	return out.Response.Allowed, msg
}

func nsWithOwner(name, owner string) *corev1.Namespace {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}
	if owner != "" {
		ns.Labels = map[string]string{"live-user": owner}
	}
	return ns
}

func TestValidate_Update(t *testing.T) {
	const tenant = "system:serviceaccount:live-cli-accounts:alice"
	const tenantLabel = "sa-live-cli-accounts.alice"

	cases := []struct {
		name        string
		user        string
		groups      []string
		ns          *corev1.Namespace
		wantAllowed bool
		wantMsg     string
	}{
		{
			// ⚠ 회귀 방지의 핵심. 라벨이 없다 = admin/시스템이 만든 NS = 테넌트 소유 아님.
			// 이걸 거부하면 스코프가 제한된 오퍼레이터가 어떤 NS 도 UPDATE 하지 못한다.
			//
			// 주체를 allowlist 에 **없는** SA 로 잡는 게 중요하다. tigera-operator 처럼
			// 등재된 SA 를 쓰면 웹훅 예외에서 조기 반환돼 라벨 검사에 도달하지 않고,
			// 그러면 이 판정이 반대로 바뀌어도 테스트가 통과해 버린다(변이 검증으로 확인).
			name:        "라벨 없는 Namespace에서 시스템 오퍼레이터의 수정 허용",
			user:        "system:serviceaccount:cert-manager:cert-manager",
			ns:          nsWithOwner("some-infra-ns", ""),
			wantAllowed: true,
		},
		{
			// allowlist 미등재 오퍼레이터도 라벨 없는 NS 라면 통과해야 한다.
			// 이게 "새 오퍼레이터를 붙일 때마다 allowlist 를 늘리지 않아도 되는" 근거다.
			name:        "allowlist 에 없는 오퍼레이터도 라벨 없는 NS 는 통과",
			user:        "system:serviceaccount:external-secrets:external-secrets",
			ns:          nsWithOwner("external-secrets", ""),
			wantAllowed: true,
		},
		{
			name:        "allowlist 에 등재된 시스템 SA 는 검증 면제",
			user:        "system:serviceaccount:argocd:argocd-application-controller",
			ns:          nsWithOwner("some-tenant-ns", "sa-live-cli-accounts.bob"),
			wantAllowed: true,
		},
		{
			name:        "소유자 본인은 통과",
			user:        tenant,
			ns:          nsWithOwner("alice-ns", tenantLabel),
			wantAllowed: true,
		},
		{
			name:        "남의 소유 NS 는 거부",
			user:        tenant,
			ns:          nsWithOwner("bob-ns", "sa-live-cli-accounts.bob"),
			wantAllowed: false,
			wantMsg:     "forbidden: not owner",
		},
		{
			name:        "보호 네임스페이스는 거부",
			user:        tenant,
			ns:          nsWithOwner("kube-system", ""),
			wantAllowed: false,
			wantMsg:     "protected namespace",
		},
		{
			name:        "system:masters 그룹은 검증 면제",
			user:        "whoever",
			groups:      []string{"system:masters"},
			ns:          nsWithOwner("bob-ns", "sa-live-cli-accounts.bob"),
			wantAllowed: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			allowed, msg := call(t, HandleValidateNamespace,
				newReview(t, admissionv1.Update, c.user, c.groups, c.ns))
			if allowed != c.wantAllowed {
				t.Errorf("allowed = %v, want %v (msg=%q)", allowed, c.wantAllowed, msg)
			}
			if c.wantMsg != "" && msg != c.wantMsg {
				t.Errorf("message = %q, want %q", msg, c.wantMsg)
			}
		})
	}
}

func TestValidate_Delete(t *testing.T) {
	const tenant = "system:serviceaccount:live-cli-accounts:alice"

	t.Run("일반 사용자의 직접 delete 는 uns 로 유도", func(t *testing.T) {
		allowed, msg := call(t, HandleValidateNamespace,
			newReview(t, admissionv1.Delete, tenant, nil, nsWithOwner("alice-ns", "sa-live-cli-accounts.alice")))
		if allowed {
			t.Fatal("allowed = true, want false")
		}
		if msg != "forbidden: use 'kubectl delete uns <name>' to delete your namespace" {
			t.Errorf("unexpected message: %q", msg)
		}
	})

	t.Run("서버 SA(uns 경유)는 통과", func(t *testing.T) {
		allowed, _ := call(t, HandleValidateNamespace,
			newReview(t, admissionv1.Delete, "system:serviceaccount:kube-system:kubemosaic", nil,
				nsWithOwner("alice-ns", "sa-live-cli-accounts.alice")))
		if !allowed {
			t.Error("allowed = false, want true — uns 삭제 경로가 막힌다")
		}
	})

	t.Run("보호 네임스페이스는 거부", func(t *testing.T) {
		allowed, msg := call(t, HandleValidateNamespace,
			newReview(t, admissionv1.Delete, tenant, nil, nsWithOwner("kube-system", "")))
		if allowed || msg != "protected namespace" {
			t.Errorf("allowed=%v msg=%q, want false/protected namespace", allowed, msg)
		}
	})
}

func TestValidate_BadRequest(t *testing.T) {
	t.Run("깨진 JSON 은 400", func(t *testing.T) {
		rec := httptest.NewRecorder()
		HandleValidateNamespace(rec, httptest.NewRequest(http.MethodPost, "/validate-namespace",
			bytes.NewReader([]byte("{not json"))))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
	})

	t.Run("request 가 nil 이면 400 (panic 금지)", func(t *testing.T) {
		body, _ := json.Marshal(admissionv1.AdmissionReview{})
		rec := httptest.NewRecorder()
		HandleValidateNamespace(rec, httptest.NewRequest(http.MethodPost, "/validate-namespace",
			bytes.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
	})
}

func TestMutate_LabelInjection(t *testing.T) {
	t.Run("테넌트가 만든 NS 에는 소유자 라벨을 주입한다", func(t *testing.T) {
		rec := httptest.NewRecorder()
		HandleMutateNamespace(rec, httptest.NewRequest(http.MethodPost, "/mutate-namespace",
			newReview(t, admissionv1.Create, "system:serviceaccount:live-cli-accounts:alice", nil,
				nsWithOwner("alice-ns", ""))))

		var out admissionv1.AdmissionReview
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Response == nil || len(out.Response.Patch) == 0 {
			t.Fatal("patch 가 비어 있다 — 라벨이 주입되지 않는다")
		}
		if !bytes.Contains(out.Response.Patch, []byte("sa-live-cli-accounts.alice")) {
			t.Errorf("patch 에 소유자가 없다: %s", out.Response.Patch)
		}
	})

	t.Run("생성 요청의 소유자 라벨을 인증된 계정으로 교체한다", func(t *testing.T) {
		const owner = "sa-live-cli-accounts.alice"
		ns := nsWithOwner("alice-ns", "not-request-owner")
		ns.Labels["project-name"] = "alice-ns"
		rec := httptest.NewRecorder()
		HandleMutateNamespace(rec, httptest.NewRequest(http.MethodPost, "/mutate-namespace",
			newReview(t, admissionv1.Create, "system:serviceaccount:live-cli-accounts:alice", nil, ns)))

		var out admissionv1.AdmissionReview
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if out.Response == nil || !out.Response.Allowed {
			t.Fatal("Namespace 생성 요청을 허용해야 한다")
		}
		var patches []struct{ Op, Path, Value string }
		if err := json.Unmarshal(out.Response.Patch, &patches); err != nil {
			t.Fatal(err)
		}
		if len(patches) != 1 || patches[0].Op != "add" || patches[0].Path != "/metadata/labels/live-user" || patches[0].Value != owner {
			t.Errorf("인증된 계정을 소유자로 지정하는 패치 필요: %v", patches)
		}
	})

	t.Run("admin 이 만든 NS 에는 주입하지 않는다 (라벨 없음 = 시스템 영역)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		HandleMutateNamespace(rec, httptest.NewRequest(http.MethodPost, "/mutate-namespace",
			newReview(t, admissionv1.Create, "kubernetes-admin", nil, nsWithOwner("infra-ns", ""))))

		var out admissionv1.AdmissionReview
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Response == nil || !out.Response.Allowed {
			t.Fatal("allowed = false, want true")
		}
		if len(out.Response.Patch) != 0 {
			t.Errorf("admin 생성 NS 에 라벨이 주입됐다: %s", out.Response.Patch)
		}
	})
}
