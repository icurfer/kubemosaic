// file_path: apiserver/node/handler.go
package node

import (
	"net/http"

	platformv1 "github.com/icurfer/kubemosaic/api/v1"
	"github.com/icurfer/kubemosaic/apiserver/common"
	"github.com/icurfer/kubemosaic/pkg/kube"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
)

type Handler struct {
	kube *kube.Client
}

func NewHandler(k *kube.Client) http.Handler {
	return &Handler{kube: k}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if common.IsWatch(r) {
		common.WriteError(w, http.StatusMethodNotAllowed, "watch not supported")
		return
	}

	if r.Method != http.MethodGet {
		common.WriteError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}

	nodes, err := h.kube.ListNodes(r.Context())
	if err != nil {
		klog.Error(err)
		common.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// 🔥 kubectl 기본 출력
	if common.WantsTable(r) {
		common.WriteJSON(w, BuildWorkerNodesTable(nodes))
		return
	}

	// 🔥 JSON 출력
	resp := &platformv1.WorkerNodeList{
		TypeMeta: metav1.TypeMeta{
			Kind:       "WorkerNodeList",
			APIVersion: platformv1.GroupName + "/" + platformv1.Version,
		},
	}

	for _, n := range nodes {
		if IsControlPlane(n) {
			continue
		}

		resp.Items = append(resp.Items, platformv1.WorkerNode{
			TypeMeta: metav1.TypeMeta{
				Kind:       "WorkerNode",
				APIVersion: platformv1.GroupName + "/" + platformv1.Version,
			},
			ObjectMeta: metav1.ObjectMeta{
				Name:              n.Name,
				CreationTimestamp: n.CreationTimestamp,
			},
			Spec: platformv1.WorkerNodeSpec{
				KubeletVersion: n.Status.NodeInfo.KubeletVersion,
				Ready:          IsReady(n),
			},
		})
	}

	common.WriteJSON(w, resp)
}
