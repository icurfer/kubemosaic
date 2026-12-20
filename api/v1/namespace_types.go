// file_path: api/v1/namespace_types.go
package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// UserNamespace represents a user-owned namespace
type UserNamespace struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   UserNamespaceSpec   `json:"spec,omitempty"`
	Status UserNamespaceStatus `json:"status,omitempty"`
}

type UserNamespaceSpec struct {
	// 향후 확장용
}

type UserNamespaceStatus struct {
	Phase string `json:"phase,omitempty"`
}

// UserNamespaceList is a list of UserNamespace
type UserNamespaceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []UserNamespace `json:"items"`
}