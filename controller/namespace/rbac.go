// file_path: controller/namespace/rbac.go
package namespace

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
	"k8s.io/klog/v2"
)

const (
	roleName      = "live-user-role"
	bindingName   = "live-user-binding"
	ownerLabelKey = "live-user"

	// ResyncInterval 은 drift correction 주기다. 공유 informer factory 의 resync
	// 로 적용되며, 수동으로 지워진 Role/RoleBinding 을 이 주기로 복원한다.
	ResyncInterval = 30 * time.Minute
)

// StartRBACController 는 주입받은 네임스페이스 informer 에 핸들러를 등록하고
// ctx 종료까지 대기한다. informer/factory 의 생성·시작은 main 소유다 —
// uns watch 허브와 같은 informer 를 공유해 apiserver LIST+WATCH 를 하나로 줄인다.
func StartRBACController(ctx context.Context, cs kubernetes.Interface, nsInf cache.SharedIndexInformer) error {
	if _, err := nsInf.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			ensureFromObj(ctx, cs, obj)
		},
		UpdateFunc: func(_, newObj any) {
			ensureFromObj(ctx, cs, newObj)
		},
	}); err != nil {
		return fmt.Errorf("namespace informer handler 등록 실패: %w", err)
	}

	if !cache.WaitForCacheSync(ctx.Done(), nsInf.HasSynced) {
		return fmt.Errorf("namespace informer cache sync failed")
	}

	<-ctx.Done()
	return nil
}

func ensureFromObj(ctx context.Context, cs kubernetes.Interface, obj any) {
	if n, ok := obj.(interface {
		GetName() string
		GetLabels() map[string]string
		GetDeletionTimestamp() *metav1.Time
	}); ok {
		// Skip namespaces that are being deleted
		if n.GetDeletionTimestamp() != nil {
			return
		}
		ensureForNamespace(ctx, cs, n.GetName(), n.GetLabels())
	}
}

func ensureForNamespace(ctx context.Context, cs kubernetes.Interface, nsName string, labels map[string]string) {
	if nsName == "" {
		return
	}
	if IsProtectedNamespace(nsName) {
		return
	}
	if labels == nil {
		return
	}

	user := labels[ownerLabelKey]
	if user == "" {
		return
	}

	if err := ensureRole(ctx, cs, nsName); err != nil {
		klog.Errorf("[RBAC] ensure Role failed ns=%s err=%v", nsName, err)
		return
	}
	if err := ensureRoleBinding(ctx, cs, nsName, user); err != nil {
		klog.Errorf("[RBAC] ensure RoleBinding failed ns=%s user=%s err=%v", nsName, user, err)
		return
	}
}

func ensureRole(ctx context.Context, cs kubernetes.Interface, namespace string) error {
	r := cs.RbacV1().Roles(namespace)
	desired := userNamespaceRules()

	existing, err := r.Get(ctx, roleName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		role := &rbacv1.Role{
			ObjectMeta: metav1.ObjectMeta{
				Name:      roleName,
				Namespace: namespace,
				Labels: map[string]string{
					"app.kubernetes.io/managed-by": "kubemosaic-controller",
				},
			},
			Rules: desired,
		}
		_, err := r.Create(ctx, role, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}

	if reflect.DeepEqual(existing.Rules, desired) {
		return nil
	}

	existing.Rules = desired
	_, err = r.Update(ctx, existing, metav1.UpdateOptions{})
	if err == nil {
		klog.Infof("[RBAC] live-user-role rules updated ns=%s", namespace)
	}
	return err
}

func ensureRoleBinding(ctx context.Context, cs kubernetes.Interface, namespace, username string) error {
	rb := cs.RbacV1().RoleBindings(namespace)

	if _, err := rb.Get(ctx, bindingName, metav1.GetOptions{}); err == nil {
		return nil
	} else if !apierrors.IsNotFound(err) {
		return err
	}

	// Parse username: "sa-<namespace>.<name>" -> ServiceAccount
	// e.g., "sa-live-cli-accounts.alice" -> namespace=live-cli-accounts, name=alice
	subject := parseSubject(username)

	bind := &rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name:      bindingName,
			Namespace: namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "kubemosaic-controller",
			},
		},
		RoleRef: rbacv1.RoleRef{
			APIGroup: rbacv1.GroupName,
			Kind:     "Role",
			Name:     roleName,
		},
		Subjects: []rbacv1.Subject{subject},
	}

	_, err := rb.Create(ctx, bind, metav1.CreateOptions{})
	return err
}

// parseSubject parses username and returns appropriate Subject
// Format: "sa-<namespace>.<name>" for ServiceAccount, otherwise User
func parseSubject(username string) rbacv1.Subject {
	// ServiceAccount format: "sa-<namespace>.<name>"
	if strings.HasPrefix(username, "sa-") {
		trimmed := strings.TrimPrefix(username, "sa-")
		if idx := strings.LastIndex(trimmed, "."); idx > 0 {
			saNamespace := trimmed[:idx]
			saName := trimmed[idx+1:]
			return rbacv1.Subject{
				Kind:      rbacv1.ServiceAccountKind,
				Name:      saName,
				Namespace: saNamespace,
			}
		}
	}

	// Fallback to User
	return rbacv1.Subject{
		Kind:     rbacv1.UserKind,
		APIGroup: rbacv1.GroupName,
		Name:     username,
	}
}

// userNamespaceRules defines the RBAC rules for namespace users
func userNamespaceRules() []rbacv1.PolicyRule {
	return []rbacv1.PolicyRule{
		// Core API - main resources
		{
			APIGroups: []string{""},
			Resources: []string{
				"pods",
				"services",
				"endpoints",
				"configmaps",
				"secrets",
				"events",
				"persistentvolumeclaims",
				"serviceaccounts",
				"replicationcontrollers",
				"resourcequotas",
				"limitranges",
			},
			Verbs: []string{"*"},
		},
		// Core API - pod subresources (restricted)
		{
			APIGroups: []string{""},
			Resources: []string{
				"pods/exec",
				"pods/log",
				"pods/logs",
				"pods/portforward",
				"pods/attach",
				"pods/proxy",
			},
			Verbs: []string{"create", "get"},
		},
		// Apps API
		{
			APIGroups: []string{"apps"},
			Resources: []string{
				"deployments",
				"replicasets",
				"statefulsets",
				"daemonsets",
			},
			Verbs: []string{"*"},
		},
		// Apps API - scale subresources
		{
			APIGroups: []string{"apps"},
			Resources: []string{
				"deployments/scale",
				"replicasets/scale",
				"statefulsets/scale",
			},
			Verbs: []string{"*"},
		},
		// Batch API
		{
			APIGroups: []string{"batch"},
			Resources: []string{
				"jobs",
				"cronjobs",
			},
			Verbs: []string{"*"},
		},
		// Autoscaling API
		{
			APIGroups: []string{"autoscaling"},
			Resources: []string{
				"horizontalpodautoscalers",
			},
			Verbs: []string{"*"},
		},
		// Policy API
		{
			APIGroups: []string{"policy"},
			Resources: []string{
				"poddisruptionbudgets",
			},
			Verbs: []string{"*"},
		},
		// Networking API
		{
			APIGroups: []string{"networking.k8s.io"},
			Resources: []string{
				"ingresses",
				"networkpolicies",
			},
			Verbs: []string{"*"},
		},
		// Coordination API
		{
			APIGroups: []string{"coordination.k8s.io"},
			Resources: []string{
				"leases",
			},
			Verbs: []string{"*"},
		},
		// Discovery API
		{
			APIGroups: []string{"discovery.k8s.io"},
			Resources: []string{
				"endpointslices",
			},
			Verbs: []string{"*"},
		},
		// Events API
		{
			APIGroups: []string{"events.k8s.io"},
			Resources: []string{
				"events",
			},
			Verbs: []string{"*"},
		},
		// Istio Networking
		{
			APIGroups: []string{"networking.istio.io"},
			Resources: []string{
				"virtualservices",
				"gateways",
				"destinationrules",
				"serviceentries",
				"sidecars",
			},
			Verbs: []string{"*"},
		},
		// Istio Security
		{
			APIGroups: []string{"security.istio.io"},
			Resources: []string{
				"authorizationpolicies",
				"peerauthentications",
				"requestauthentications",
			},
			Verbs: []string{"*"},
		},
		// cert-manager
		{
			APIGroups: []string{"cert-manager.io"},
			Resources: []string{
				"certificates",
				"issuers",
			},
			Verbs: []string{"*"},
		},
		// Prometheus Operator (monitoring)
		{
			APIGroups: []string{"monitoring.coreos.com"},
			Resources: []string{
				"servicemonitors",
				"podmonitors",
				"prometheusrules",
			},
			Verbs: []string{"*"},
		},
		// Gateway API
		{
			APIGroups: []string{"gateway.networking.k8s.io"},
			Resources: []string{
				"gateways",
				"httproutes",
				"grpcroutes",
				"tcproutes",
				"tlsroutes",
			},
			Verbs: []string{"*"},
		},
		// Argo Rollouts
		{
			APIGroups: []string{"argoproj.io"},
			Resources: []string{
				"rollouts",
				"analysisruns",
				"analysistemplates",
				"experiments",
			},
			Verbs: []string{"*"},
		},
		// Argo Workflows
		{
			APIGroups: []string{"argoproj.io"},
			Resources: []string{
				"workflows",
				"workflowtemplates",
				"cronworkflows",
			},
			Verbs: []string{"*"},
		},
		// KEDA (이벤트 기반 오토스케일러)
		{
			APIGroups: []string{"keda.sh"},
			Resources: []string{
				"scaledobjects",
				"scaledjobs",
				"triggerauthentications",
			},
			Verbs: []string{"*"},
		},
		// RBAC (restricted)
		{
			APIGroups: []string{"rbac.authorization.k8s.io"},
			Resources: []string{
				"roles",
				"rolebindings",
			},
			Verbs: []string{"get", "list", "watch", "create"},
		},
	}
}