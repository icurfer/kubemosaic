// file_path: apiserver/namespace/watch_test.go
//
// watch 가시성 판정과 허브 fan-out. visible() 이 FilterByOwner/FilterSystem 과
// 어긋나면 목록에 없는 네임스페이스가 watch 로 새거나 그 반대가 된다.
package namespace

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/tools/cache"
)

func TestVisible(t *testing.T) {
	nsWith := func(name, owner string) *corev1.Namespace {
		labels := map[string]string{}
		if owner != "" {
			labels["live-user"] = owner
		}
		return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}}
	}

	cases := []struct {
		desc    string
		ns      *corev1.Namespace
		isAdmin bool
		user    string
		want    bool
	}{
		{"소유자는 자기 NS 를 본다", nsWith("a-ns", "sa-ns.alice"), false, "sa-ns.alice", true},
		{"타인 NS 는 안 보인다", nsWith("b-ns", "sa-ns.bob"), false, "sa-ns.alice", false},
		{"라벨 없는 NS 는 테넌트에게 안 보인다", nsWith("infra", ""), false, "sa-ns.alice", false},
		{"빈 라벨 값은 누구의 것도 아니다", nsWith("weird", ""), false, "", false},
		{"admin 은 일반 NS 전부", nsWith("infra", ""), true, "admin", true},
		{"admin 도 시스템 NS 는 제외 (FilterSystem 과 동일)", nsWith("kube-system", ""), true, "admin", false},
		{"테넌트도 시스템 NS 제외", nsWith("kube-system", "sa-ns.alice"), false, "sa-ns.alice", false},
		{"nil 은 안 보인다", nil, true, "admin", false},
	}
	for _, c := range cases {
		if got := visible(c.ns, c.isAdmin, c.user); got != c.want {
			t.Errorf("%s: visible()=%v, want %v", c.desc, got, c.want)
		}
	}
}

// 허브가 informer 이벤트를 구독자에게 전달하는지 — fake clientset 으로 실제
// informer 파이프라인을 태운다.
func TestWatchHubFanOut(t *testing.T) {
	cs := fake.NewSimpleClientset()
	factory := informers.NewSharedInformerFactory(cs, 0)
	inf := factory.Core().V1().Namespaces().Informer()
	hub := NewWatchHub(inf)

	stop := make(chan struct{})
	defer close(stop)
	factory.Start(stop)
	if !cache.WaitForCacheSync(stop, inf.HasSynced) {
		t.Fatal("informer cache sync failed")
	}

	ch := hub.Subscribe()
	defer hub.Unsubscribe(ch)

	ctx := context.Background()
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name:   "hub-test",
		Labels: map[string]string{"live-user": "sa-ns.alice"},
	}}
	if _, err := cs.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}

	recv := func(wantType string) nsEvent {
		t.Helper()
		select {
		case e := <-ch:
			if e.Type != wantType || e.NS == nil || e.NS.Name != "hub-test" {
				t.Fatalf("event = %s/%v, want %s/hub-test", e.Type, e.NS, wantType)
			}
			return e
		case <-time.After(3 * time.Second):
			t.Fatalf("%s 이벤트가 3초 내에 오지 않음", wantType)
			return nsEvent{}
		}
	}
	recv("ADDED")

	if err := cs.CoreV1().Namespaces().Delete(ctx, "hub-test", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	recv("DELETED")
}

// Unsubscribe 이후에는 채널이 닫히고 broadcast 가 패닉 없이 지나가야 한다.
func TestWatchHubUnsubscribe(t *testing.T) {
	h := &WatchHub{subs: map[chan nsEvent]struct{}{}}
	ch := h.Subscribe()
	h.Unsubscribe(ch)
	h.Unsubscribe(ch) // 이중 해지 안전
	if _, open := <-ch; open {
		t.Error("Unsubscribe 후 채널이 열려 있음")
	}
	h.broadcast(nsEvent{Type: "ADDED", NS: &corev1.Namespace{}}) // 구독자 없음 — no-op
}
