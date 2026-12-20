// file_path: apiserver/namespace/filter.go
package namespace

import corev1 "k8s.io/api/core/v1"

func FilterByOwner(namespaces []corev1.Namespace, user string) []corev1.Namespace {
	out := []corev1.Namespace{}
	// 빈 사용자명은 어떤 것도 소유하지 않는다. 이 가드가 없으면 live-user 라벨이
	// 빈 문자열인 NS 를 빈 사용자명이 가져간다("" == ""). 실제 경로에서는
	// ServeHTTP 가 user=="" 를 401 로 먼저 막지만, 함수 자체의 계약을 지킨다.
	if user == "" {
		return out
	}
	for _, ns := range namespaces {
		if isSystem(ns.Name) {
			continue
		}
		if owner := ns.Labels["live-user"]; owner != "" && owner == user {
			out = append(out, ns)
		}
	}
	return out
}

// FilterSystem 은 시스템 NS 만 제외한 전체 목록을 반환한다 (admin 용 view).
func FilterSystem(namespaces []corev1.Namespace) []corev1.Namespace {
	out := []corev1.Namespace{}
	for _, ns := range namespaces {
		if isSystem(ns.Name) {
			continue
		}
		out = append(out, ns)
	}
	return out
}

func isSystem(name string) bool {
	switch name {
	case "kube-system", "kube-public", "kube-node-lease":
		return true
	default:
		return false
	}
}
