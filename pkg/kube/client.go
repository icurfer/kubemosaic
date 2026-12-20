// file_path: pkg/kube/client.go
package kube

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

type Client struct {
	client kubernetes.Interface
}

func New(cfg *rest.Config) (*Client, error) {
	c, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &Client{client: c}, nil
}

// Clientset 은 informer factory 생성 등 client-go 원본 인터페이스가 필요한
// 곳에 내부 클라이언트를 노출한다. 새 클라이언트를 또 만들지 않기 위함.
func (c *Client) Clientset() kubernetes.Interface {
	return c.client
}

// ListNamespaces 는 리스트 전체를 반환한다. 호출측이 ListMeta.ResourceVersion 을
// 응답에 실어야 kubectl informer 가 watch 시작점을 잡을 수 있다.
func (c *Client) ListNamespaces(ctx context.Context) (*corev1.NamespaceList, error) {
	return c.client.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
}

func (c *Client) GetNamespace(ctx context.Context, name string) (*corev1.Namespace, error) {
	return c.client.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
}

func (c *Client) CreateNamespace(ctx context.Context, ns *corev1.Namespace) (*corev1.Namespace, error) {
	return c.client.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{})
}

func (c *Client) UpdateNamespace(ctx context.Context, ns *corev1.Namespace) (*corev1.Namespace, error) {
	return c.client.CoreV1().Namespaces().Update(ctx, ns, metav1.UpdateOptions{})
}

func (c *Client) DeleteNamespace(ctx context.Context, name string) error {
	return c.client.CoreV1().Namespaces().Delete(ctx, name, metav1.DeleteOptions{})
}

func (c *Client) ListNodes(ctx context.Context) ([]corev1.Node, error) {
	l, err := c.client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	return l.Items, nil
}