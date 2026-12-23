// file_path: apiserver/common/auth_test.go
//
// Namespace 웹훅의 시스템 계정 예외와 집계 API의 관리자 권한을 검증한다.
// 시스템 통합의 ServiceAccount 분류와 테넌트 계정의 분리를 검증한다.
package common

import "testing"

func TestIsSystemAccount(t *testing.T) {
	cases := []struct {
		user string
		want bool
	}{
		// system:* — 단 ServiceAccount 형식은 제외돼야 한다
		{"system:kube-controller-manager", true},
		{"system:kube-scheduler", true},
		{"system:node:worker01", true},
		{"system:serviceaccount:live-cli-accounts:alice", false}, // ← 테넌트. 통과시키면 격리가 무너진다

		// 네임스페이스 기반 allowlist
		{"system:serviceaccount:kube-system:kubemosaic", true},
		{"system:serviceaccount:kube-system:generic-garbage-collector", true},
		{"system:serviceaccount:cattle-system:rancher", true},
		{"system:serviceaccount:argocd:argocd-application-controller", true},
		{"system:serviceaccount:tigera-operator:tigera-operator", true},
		{"system:serviceaccount:gpu-operator:gpu-operator", true},

		// 미등재
		{"system:serviceaccount:cert-manager:cert-manager", false},
		{"kubernetes-admin", false}, // IsSystemAccount 이 아니라 IsClusterAdmin 의 몫
		{"alice", false},
		{"", false},
	}

	for _, c := range cases {
		if got := IsSystemAccount(c.user); got != c.want {
			t.Errorf("IsSystemAccount(%q) = %v, want %v", c.user, got, c.want)
		}
	}
}

func TestIsClusterAdmin(t *testing.T) {
	cases := []struct {
		name   string
		user   string
		groups []string
		want   bool
	}{
		{"kubeadm 기본 admin", "kubernetes-admin", nil, true},
		{"system:masters 그룹", "whoever", []string{"system:masters"}, true},
		{"여러 그룹 중 하나가 masters", "whoever", []string{"a", "system:masters", "b"}, true},
		{"시스템 SA의 집계 API 관리자 권한 거부", "system:serviceaccount:kube-system:kubemosaic", nil, false},
		{"플랫폼 SA의 집계 API 관리자 권한 거부", "system:serviceaccount:cattle-system:rancher", nil, false},
		{"테넌트는 아니다", "system:serviceaccount:live-cli-accounts:alice", []string{"system:authenticated"}, false},
		{"일반 사용자도 아니다", "alice", []string{"system:authenticated"}, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsClusterAdmin(c.user, c.groups); got != c.want {
				t.Errorf("IsClusterAdmin(%q, %v) = %v, want %v", c.user, c.groups, got, c.want)
			}
		})
	}
}

func TestNormalizeUsername(t *testing.T) {
	// live-user 라벨 값이 되므로 K8s 라벨 규칙(63자, 제한 문자)을 지켜야 한다.
	cases := []struct{ in, want string }{
		{"system:serviceaccount:live-cli-accounts:alice", "sa-live-cli-accounts.alice"},
		{"system:serviceaccount:tenant-admin:tenant-admin", "sa-tenant-admin.tenant-admin"},
		{"alice", "alice"},
		{"user@tenant.example.com", "user-tenant.example.com"},
		{"system:serviceaccount:broken", "system-serviceaccount-broken"}, // 형식 미달 → 치환만
	}

	for _, c := range cases {
		if got := NormalizeUsername(c.in); got != c.want {
			t.Errorf("NormalizeUsername(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
