// file_path: controller/namespace/controller.go
package namespace

// NOTE:
// 현재 구조에서는 controller-runtime 기반 Reconciler를 사용하지 않는다.
// Namespace 제어는 Admission(Webhook)만으로 충분하다.
//
// 향후 요구사항:
// - namespace lifecycle tracking
// - quota / limitrange 자동 생성
// - external system sync
//
// 이 경우에만 Reconciler 추가
