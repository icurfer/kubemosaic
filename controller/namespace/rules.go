// file_path: controller/namespace/rules.go
package namespace

import (
	"os"
	"sort"
	"strings"
	"sync"

	"k8s.io/klog/v2"
)

// EnvProtectedNamespaces: 추가 보호 네임스페이스를 콤마로 구분해 받는다.
// Helm 의 .Values.protectedNamespaces 가 이 값을 채운다.
const EnvProtectedNamespaces = "PROTECTED_NAMESPACES"

// coreProtected: 어떤 설정으로도 해제할 수 없는 Kubernetes 코어 네임스페이스.
// 설정 실수로 kube-system 이 보호에서 빠지는 사고를 막기 위해 항상 합집합으로 넣는다.
var coreProtected = []string{"kube-system", "kube-public", "kube-node-lease"}

// defaultExtraProtected: 환경마다 다른 플랫폼 네임스페이스의 기본값.
// 이름 자체가 클러스터마다 다르므로 (예: 모니터링 스택을 observability 로 쓰는 경우)
// 하드코딩하지 않고 설정으로 덮어쓸 수 있어야 한다.
var defaultExtraProtected = []string{"monitoring", "argocd", "istio-system"}

var (
	protectedOnce sync.Once
	protectedSet  map[string]struct{}
)

// buildProtectedSet 은 환경변수 값으로부터 보호 집합을 만든다.
// sync.Once 캐시와 분리된 순수 함수라 테스트에서 입력을 바꿔가며 검증할 수 있다.
//
//	set=false        → 코드 기본값(defaultExtraProtected) 사용
//	set=true, raw="" → 추가 보호 없음 (코어만)
//
// 코어 3개는 어떤 입력으로도 빠지지 않는다.
func buildProtectedSet(raw string, set bool) map[string]struct{} {
	out := make(map[string]struct{}, len(coreProtected)+4)
	for _, n := range coreProtected {
		out[n] = struct{}{}
	}

	extra := defaultExtraProtected
	if set {
		extra = nil
		for _, n := range strings.Split(raw, ",") {
			if n = strings.TrimSpace(n); n != "" {
				extra = append(extra, n)
			}
		}
	}
	for _, n := range extra {
		out[n] = struct{}{}
	}
	return out
}

func loadProtected() {
	raw, set := os.LookupEnv(EnvProtectedNamespaces)
	protectedSet = buildProtectedSet(raw, set)

	names := make([]string, 0, len(protectedSet))
	for n := range protectedSet {
		names = append(names, n)
	}
	sort.Strings(names) // 로그가 실행마다 뒤바뀌지 않게
	klog.Infof("[RULES] protected namespaces (%d): %s", len(names), strings.Join(names, ", "))
}

// IsProtectedNamespace 는 해당 네임스페이스가 보호 대상인지 판정한다.
//
// ⚠ 이건 **거부 목록**이지 예외 목록이 아니다. 막힌 컴포넌트를 풀어주려고 여기에
// 추가하면 거부 사유만 "protected namespace" 로 바뀌고 더 악화된다.
// 통과시키려면 apiserver/common/auth.go 의 IsSystemAccount 쪽을 봐야 한다.
//
// 보호의 의미:
//   - Validating Webhook: 일반 사용자의 DELETE/UPDATE 를 거부 (admin 은 우회)
//   - RBAC Controller: live-user-role/binding 을 만들지 않고 건너뜀
func IsProtectedNamespace(name string) bool {
	protectedOnce.Do(loadProtected)
	_, ok := protectedSet[name]
	return ok
}
