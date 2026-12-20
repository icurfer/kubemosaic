// file_path: api/v1/groupversion.go
package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	GroupName = "aggregation.kubemosaic.example.com"
	Version   = "v1"
)

var (
	GroupVersion = schema.GroupVersion{Group: GroupName, Version: Version}

	SchemeGroupVersion = metav1.GroupVersion{
		Group:   GroupVersion.Group,
		Version: GroupVersion.Version,
	}
)

func Kind(kind string) schema.GroupKind {
	return GroupVersion.WithKind(kind).GroupKind()
}

func Resource(resource string) schema.GroupResource {
	return GroupVersion.WithResource(resource).GroupResource()
}
