// file_path: apiserver/node/filter.go
package node

import corev1 "k8s.io/api/core/v1"

func IsControlPlane(n corev1.Node) bool {
	if n.Labels == nil {
		return false
	}
	if _, ok := n.Labels["node-role.kubernetes.io/control-plane"]; ok {
		return true
	}
	if _, ok := n.Labels["node-role.kubernetes.io/master"]; ok {
		return true
	}
	return false
}
