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

// IsClusterAdmin 은 UserNamespace에서 다른 소유자의 작업을 관리할 수 있는지 판정한다.
// - kubernetes-admin (kubeadm 기본 admin 인증서)
// - system:masters 그룹 보유자
func IsClusterAdmin(username string, groups []string) bool {
	if username == "kubernetes-admin" {
		return true
	}
	for _, g := range groups {
		if g == "system:masters" {
			return true
		}
	}
	return false
}

// IsNamespaceAdmissionExempt 는 Namespace 웹훅에서 검사를 면제할 주체를 판정한다.
func IsNamespaceAdmissionExempt(username string, groups []string) bool {
	return IsClusterAdmin(username, groups) || IsSystemAccount(username)
}

// IsSystemAccount 는 Namespace 웹훅의 시스템 계정 예외에 사용한다.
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
