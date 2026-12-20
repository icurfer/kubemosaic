// file_path: apiserver/node/table_test.go
//
// wno AGE 컬럼. 일 단위로 잘라내면 방금 합류한 노드가 "0d" 로 보인다 —
package node

import (
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestNodeAge(t *testing.T) {
	nodeCreatedAgo := func(d time.Duration) *corev1.Node {
		return &corev1.Node{ObjectMeta: metav1.ObjectMeta{
			CreationTimestamp: metav1.NewTime(time.Now().Add(-d)),
		}}
	}

	cases := []struct {
		desc string
		ago  time.Duration
		want string
	}{
		{"93초 전 합류한 노드", 93 * time.Second, "93s"},
		{"5분 전", 5 * time.Minute, "5m"},
		{"3시간 전", 3 * time.Hour, "3h"},
		{"108일 전", 108 * 24 * time.Hour, "108d"},
	}
	for _, c := range cases {
		if got := nodeAge(nodeCreatedAgo(c.ago)); got != c.want {
			t.Errorf("%s: nodeAge()=%q, want %q", c.desc, got, c.want)
		}
	}

	// 하루 미만이 "0d" 로 뭉개지지 않아야 한다 (수정 전 동작)
	if got := nodeAge(nodeCreatedAgo(30 * time.Second)); got == "0d" {
		t.Error("하루 미만 노드가 여전히 0d 로 표시됨")
	}

	// CreationTimestamp 가 비어 있으면 1970년 기준의 거대한 값이 아니라 <unknown>
	if got := nodeAge(&corev1.Node{}); got != "<unknown>" {
		t.Errorf("빈 CreationTimestamp: nodeAge()=%q, want <unknown>", got)
	}
}

func TestBuildWorkerNodesTableExcludesControlPlane(t *testing.T) {
	nodes := []corev1.Node{
		{ObjectMeta: metav1.ObjectMeta{
			Name:              "k8s-master",
			Labels:            map[string]string{"node-role.kubernetes.io/control-plane": ""},
			CreationTimestamp: metav1.NewTime(time.Now().Add(-time.Hour)),
		}},
		{ObjectMeta: metav1.ObjectMeta{
			Name:              "worker-a",
			CreationTimestamp: metav1.NewTime(time.Now().Add(-93 * time.Second)),
		}},
	}

	table := BuildWorkerNodesTable(nodes)
	if len(table.Rows) != 1 {
		t.Fatalf("행 %d개, want 1 (control-plane 제외)", len(table.Rows))
	}
	cells := table.Rows[0].Cells
	if cells[0] != "worker-a" {
		t.Errorf("NAME=%v, want worker-a", cells[0])
	}
	if age, _ := cells[3].(string); strings.HasSuffix(age, "d") {
		t.Errorf("AGE=%q — 93초짜리 노드가 일 단위로 표시됨", age)
	}
}
