// file_path: apiserver/common/user.go
package common

import (
	"net/http"
	"strings"
)

func RemoteUser(r *http.Request) string {
	return r.Header.Get("X-Remote-User")
}

// NormalizeUsername converts username to a valid Kubernetes label value
// - 인증서 기반: alice → alice
// - ServiceAccount: system:serviceaccount:default:alice → sa-default.alice
// - OIDC/기타: user@tenant.example.com → user-tenant.example.com
func NormalizeUsername(username string) string {
	var normalized string

	// ServiceAccount 형식: system:serviceaccount:<namespace>:<n>
	if strings.HasPrefix(username, "system:serviceaccount:") {
		parts := strings.Split(username, ":")
		if len(parts) >= 4 {
			// sa-<namespace>.<n> 형식
			normalized = "sa-" + parts[2] + "." + parts[3]
		} else {
			normalized = username
		}
	} else {
		normalized = username
	}

	// 라벨 값으로 유효하게 변환
	normalized = sanitizeLabelValue(normalized)

	return normalized
}

// sanitizeLabelValue ensures the string is a valid Kubernetes label value
func sanitizeLabelValue(s string) string {
	// 허용되지 않는 문자 치환
	s = strings.ReplaceAll(s, ":", "-")
	s = strings.ReplaceAll(s, "@", "-")
	s = strings.ReplaceAll(s, "/", ".")

	// 63자 제한
	if len(s) > 63 {
		s = s[:63]
	}

	// 끝이 alphanumeric이 아니면 제거
	s = strings.TrimRight(s, "-_.")

	// 시작이 alphanumeric이 아니면 제거
	s = strings.TrimLeft(s, "-_.")

	return s
}
