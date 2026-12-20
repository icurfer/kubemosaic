// file_path: apiserver/node/table.go
package node

import (
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/duration"
)

func nodeStatus(n *corev1.Node) string {
	if IsReady(*n) {
		return "Ready"
	}
	return "NotReady"
}

func nodeRoles(n *corev1.Node) string {
	if _, ok := n.Labels["node-role.kubernetes.io/control-plane"]; ok {
		return "control-plane"
	}
	if _, ok := n.Labels["node-role.kubernetes.io/master"]; ok {
		return "master"
	}
	return "<none>"
}

// nodeAge: K8s 표준 출력과 같은 상대 시간. 일 단위로 잘라내면 갓 합류한 노드가
// 전부 "0d" 로 보인다 (uns 는 dev_0.0.31 에서 같은 문제를 고쳤다).
func nodeAge(n *corev1.Node) string {
	if n.CreationTimestamp.IsZero() {
		return "<unknown>"
	}
	return duration.HumanDuration(time.Since(n.CreationTimestamp.Time))
}

func BuildWorkerNodesTable(nodes []corev1.Node) *metav1.Table {
	t := &metav1.Table{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Table",
			APIVersion: "meta.k8s.io/v1",
		},
		ColumnDefinitions: []metav1.TableColumnDefinition{
			{Name: "NAME", Type: "string"},
			{Name: "STATUS", Type: "string"},
			{Name: "ROLES", Type: "string"},
			{Name: "AGE", Type: "string"},
			{Name: "VERSION", Type: "string"},
		},
	}

	for i := range nodes {
		n := &nodes[i]

		if IsControlPlane(*n) {
			continue
		}

		t.Rows = append(t.Rows, metav1.TableRow{
			Cells: []interface{}{
				n.Name,
				nodeStatus(n),
				nodeRoles(n),
				nodeAge(n),
				n.Status.NodeInfo.KubeletVersion,
			},
		})
	}

	return t
}
