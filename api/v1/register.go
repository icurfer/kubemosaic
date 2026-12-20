// file_path: api/v1/register.go
package v1

import (
	"k8s.io/apimachinery/pkg/runtime"
)

func AddToScheme(s *runtime.Scheme) error {
	// Aggregated API는 apiserver side에서 JSON/Table을 직접 내려주므로
	// 여기서 Scheme 등록은 “kubectl이 APIGroup을 인식”하는데 도움이 될 수 있지만,
	// 현재 구조에선 필수는 아님.
	// (필요 시 타입들을 여기에 AddKnownTypes로 등록)
	return nil
}
