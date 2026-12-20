// file_path: apiserver/namespace/handler_test.go
//
// uns 응답 오브젝트 변환. UID/ResourceVersion 이 빠지면 kubectl 의 삭제 대기
// informer 가 watch 를 이어받지 못해 백오프 없이 재접속을 반복한다 (v0.2.5 수정).
package namespace

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestToUserNamespace(t *testing.T) {
	src := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "alice-ns",
			UID:             types.UID("uid-1234"),
			ResourceVersion: "98765",
			Labels:          map[string]string{"live-user": "sa-ns.alice"},
			Annotations:     map[string]string{"memo": "x"},
		},
		Status: corev1.NamespaceStatus{Phase: corev1.NamespaceTerminating},
	}

	got := toUserNamespace(src)

	if got.Kind != "UserNamespace" {
		t.Errorf("Kind = %q, want UserNamespace", got.Kind)
	}
	if got.Name != "alice-ns" {
		t.Errorf("Name = %q, want alice-ns", got.Name)
	}
	// 회귀 방지의 핵심: 이 두 필드는 절대 비어서 나가면 안 된다
	if got.UID != types.UID("uid-1234") {
		t.Errorf("UID = %q, want uid-1234 (누락 시 kubectl watch hot-loop)", got.UID)
	}
	if got.ResourceVersion != "98765" {
		t.Errorf("ResourceVersion = %q, want 98765 (누락 시 kubectl watch hot-loop)", got.ResourceVersion)
	}
	if got.Labels["live-user"] != "sa-ns.alice" {
		t.Errorf("Labels[live-user] = %q, want sa-ns.alice", got.Labels["live-user"])
	}
	if got.Annotations["memo"] != "x" {
		t.Errorf("Annotations[memo] = %q, want x", got.Annotations["memo"])
	}
	if got.Status.Phase != string(corev1.NamespaceTerminating) {
		t.Errorf("Status.Phase = %q, want Terminating", got.Status.Phase)
	}
}
