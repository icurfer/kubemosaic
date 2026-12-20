// file_path: apiserver/namespace/table.go
package namespace

import (
	"encoding/json"
	"time"

	platformv1 "github.com/icurfer/kubemosaic/api/v1"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/duration"
)

type NamespaceRow struct {
	Name        string
	Status      string
	Age         metav1.Time
	Labels      map[string]string
	Annotations map[string]string
}

func BuildNamespacesTable(rows []NamespaceRow) *metav1.Table {
	table := &metav1.Table{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Table",
			APIVersion: "meta.k8s.io/v1",
		},
		ColumnDefinitions: []metav1.TableColumnDefinition{
			{Name: "NAME", Type: "string"},
			{Name: "STATUS", Type: "string"},
			{Name: "AGE", Type: "string"},
			{Name: "OWNER", Type: "string", Description: "live-user 라벨 (소유자)"},
			{Name: "PROJECT", Type: "string", Description: "project-name 라벨"},
		},
	}

	for _, r := range rows {
		// PartialObjectMetadata for --show-labels support
		partialMeta := &metav1.PartialObjectMetadata{
			TypeMeta: metav1.TypeMeta{
				Kind:       "UserNamespace",
				APIVersion: platformv1.GroupVersion.String(),
			},
			ObjectMeta: metav1.ObjectMeta{
				Name:        r.Name,
				Labels:      r.Labels,
				Annotations: r.Annotations,
			},
		}

		rawObj, _ := json.Marshal(partialMeta)

		owner := ""
		project := ""
		if r.Labels != nil {
			owner = r.Labels["live-user"]
			project = r.Labels["project-name"]
		}

		// K8s 표준 ns/pod 출력과 동일하게 사람이 읽기 좋은 상대 시간으로 변환.
		age := "<unknown>"
		if !r.Age.IsZero() {
			age = duration.HumanDuration(time.Since(r.Age.Time))
		}

		table.Rows = append(table.Rows, metav1.TableRow{
			Cells: []interface{}{
				r.Name,
				r.Status,
				age,
				owner,
				project,
			},
			Object: runtime.RawExtension{Raw: rawObj},
		})
	}

	return table
}
