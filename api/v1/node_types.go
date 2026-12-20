// file_path: api/v1/node_types.go
package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

type WorkerNode struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              WorkerNodeSpec `json:"spec,omitempty"`
}

type WorkerNodeSpec struct {
	IP             string `json:"ip"`
	KubeletVersion string `json:"kubeletVersion"`
	Ready          bool   `json:"ready"`
}

type WorkerNodeList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []WorkerNode `json:"items"`
}
