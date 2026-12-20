// file_path: apiserver/namespace/filter_test.go
//
// 테넌트 격리의 실질 지점. FilterByOwner 가 새면 남의 네임스페이스가 목록에 노출된다.
package namespace

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func ns(name string, labels map[string]string) corev1.Namespace {
	return corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}}
}

func names(list []corev1.Namespace) string {
	out := make([]string, 0, len(list))
	for _, n := range list {
		out = append(out, n.Name)
	}
	return strings.Join(out, ",")
}

func fixture() []corev1.Namespace {
	return []corev1.Namespace{
		ns("kube-system", nil),
		ns("kube-public", nil),
		ns("kube-node-lease", nil),
		ns("calico-system", nil), // 인프라 — 라벨 없음
		ns("alice-ns", map[string]string{"live-user": "sa-ns.alice"}),  // 테넌트 alice
		ns("alice-ns2", map[string]string{"live-user": "sa-ns.alice"}), // 테넌트 alice
		ns("bob-ns", map[string]string{"live-user": "sa-ns.bob"}),      // 테넌트 bob
		ns("weird", map[string]string{"live-user": ""}),                // 빈 라벨
	}
}

func TestFilterByOwner(t *testing.T) {
	t.Run("자기 소유만 보인다", func(t *testing.T) {
		got := names(FilterByOwner(fixture(), "sa-ns.alice"))
		if got != "alice-ns,alice-ns2" {
			t.Errorf("got %q, want %q", got, "alice-ns,alice-ns2")
		}
	})

	t.Run("남의 것은 보이지 않는다", func(t *testing.T) {
		got := names(FilterByOwner(fixture(), "sa-ns.bob"))
		if got != "bob-ns" {
			t.Errorf("got %q, want %q", got, "bob-ns")
		}
	})

	t.Run("소유 NS 가 없으면 빈 목록", func(t *testing.T) {
		if got := names(FilterByOwner(fixture(), "sa-ns.carol")); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("빈 사용자명으로 빈 라벨 NS 를 가로챌 수 없다", func(t *testing.T) {
		// "" == "" 로 매칭되면 라벨이 빈 NS 를 누구나 가져간다.
		if got := names(FilterByOwner(fixture(), "")); got != "" {
			t.Errorf("빈 사용자명이 %q 를 가져갔다", got)
		}
	})

	t.Run("코어 시스템 NS 는 어떤 경우에도 안 나온다", func(t *testing.T) {
		list := append(fixture(), ns("kube-system", map[string]string{"live-user": "sa-ns.alice"}))
		if got := names(FilterByOwner(list, "sa-ns.alice")); strings.Contains(got, "kube-system") {
			t.Errorf("kube-system 이 노출됐다: %q", got)
		}
	})
}

func TestFilterSystem(t *testing.T) {
	// admin 뷰: 코어 3개만 제외하고 전부 보인다 (admin 은 격리 대상이 아니다 — 설계)
	got := names(FilterSystem(fixture()))
	want := "calico-system,alice-ns,alice-ns2,bob-ns,weird"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
