// file_path: apiserver/common/auth.go
package common

import (
	"net/http"
	"strings"
)

// RemoteGroups returns the groups passed by the kube-apiserver via X-Remote-Group.
// 헤더는 그룹 수만큼 반복 등장하므로 Header.Values 로 모두 수집한다.
func RemoteGroups(r *http.Request) []string {
	return r.Header.Values("X-Remote-Group")
}

// IsClusterAdmin reports whether the caller should bypass owner-based ACL.
// - kubernetes-admin (kubeadm 기본 admin 인증서)
// - system:masters 그룹 보유자
// - 시스템 ServiceAccount (IsSystemAccount 정의 참고)
func IsClusterAdmin(username string, groups []string) bool {
	if username == "kubernetes-admin" {
		return true
	}
	if IsSystemAccount(username) {
		return true
	}
	for _, g := range groups {
		if g == "system:masters" {
			return true
		}
	}
	return false
}

// IsSystemAccount 는 K8s 기본/플랫폼 시스템 SA 패턴인지 판정한다.
// 새 시스템 통합을 추가할 때 이 함수의 패턴 목록을 갱신한다.
func IsSystemAccount(username string) bool {
	// system:* (kube-controller-manager, kube-scheduler 등)
	if strings.HasPrefix(username, "system:") && !strings.HasPrefix(username, "system:serviceaccount:") {
		return true
	}
	// kube-system 네임스페이스 SA
	if strings.HasPrefix(username, "system:serviceaccount:kube-system:") {
		return true
	}
	// Rancher
	if strings.HasPrefix(username, "system:serviceaccount:cattle-") {
		return true
	}
	// ArgoCD
	if strings.HasPrefix(username, "system:serviceaccount:argocd:") {
		return true
	}
	// Tigera Operator (Calico)
	if strings.HasPrefix(username, "system:serviceaccount:tigera-operator:") {
		return true
	}
	// NVIDIA GPU Operator
	if strings.HasPrefix(username, "system:serviceaccount:gpu-operator:") {
		return true
	}
	return false
}
