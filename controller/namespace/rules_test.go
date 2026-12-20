// file_path: controller/namespace/rules_test.go
package namespace

import (
	"sort"
	"strings"
	"testing"
)

func keys(m map[string]struct{}) string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func TestBuildProtectedSet(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		set  bool
		want string
	}{
		{
			name: "env 미설정이면 코드 기본값",
			set:  false,
			want: "argocd,istio-system,kube-node-lease,kube-public,kube-system,monitoring",
		},
		{
			name: "env 로 덮어쓰면 기본값은 빠진다",
			raw:  "observability", set: true,
			want: "kube-node-lease,kube-public,kube-system,observability",
		},
		{
			name: "빈 문자열이면 추가 보호 없음 (코어만)",
			raw:  "", set: true,
			want: "kube-node-lease,kube-public,kube-system",
		},
		{
			name: "공백과 빈 항목은 무시",
			raw:  " a , , b ,", set: true,
			want: "a,b,kube-node-lease,kube-public,kube-system",
		},
		{
			// 설정 실수로 kube-system 이 보호에서 빠지면 테넌트가 건드릴 수 있게 된다.
			// 코어는 어떤 입력으로도 유지돼야 한다.
			name: "코어는 설정으로 해제할 수 없다",
			raw:  "only-this", set: true,
			want: "kube-node-lease,kube-public,kube-system,only-this",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := keys(buildProtectedSet(c.raw, c.set)); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestIsProtectedNamespace(t *testing.T) {
	// 기본 구성(env 미설정) 기준. sync.Once 라 프로세스당 한 번만 로드된다.
	for _, n := range []string{"kube-system", "kube-public", "kube-node-lease", "monitoring", "argocd", "istio-system"} {
		if !IsProtectedNamespace(n) {
			t.Errorf("%s 는 보호 대상이어야 한다", n)
		}
	}
	for _, n := range []string{"demo-sd", "default", "observability", ""} {
		if IsProtectedNamespace(n) {
			t.Errorf("%q 는 보호 대상이 아니어야 한다", n)
		}
	}
}
