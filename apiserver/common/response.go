// file_path: apiserver/common/response.go
package common

import (
	"encoding/json"
	"net/http"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func WriteJSON(w http.ResponseWriter, obj any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(obj)
}

func WriteError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(metav1.Status{
		TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
		Status:   metav1.StatusFailure,
		Message:  msg,
		Code:     int32(code),
	})
}

func WantsTable(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return containsTable(accept)
}

func containsTable(accept string) bool {
	return strings.Contains(accept, "as=Table") &&
		strings.Contains(accept, "meta.k8s.io")
}

func IsWatch(r *http.Request) bool {
	q := r.URL.Query()
	return q.Get("watch") == "true" || q.Get("watch") == "1"
}
