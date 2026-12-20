// file_path: apiserver/namespace/watch.go
//
// 네임스페이스 informer 이벤트를 watch 구독자들에게 fan-out 하는 허브.
// 가시성 판정(visible)은 목록 조회의 FilterByOwner/FilterSystem 과 같은 의미론을
// 따라야 한다 — 목록에 보이는 것만 watch 로도 흘러야 한다.
package namespace

import (
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/klog/v2"
)

// nsEvent 는 허브가 구독자에게 전달하는 원본 이벤트다.
// Old 는 MODIFIED 일 때만 채워진다 — 라벨 변경으로 구독자 시야에서 벗어나는
// 전환(소유권 이탈)을 감지해 DELETED 로 바꿔 보내기 위해 필요하다.
type nsEvent struct {
	Type string // ADDED | MODIFIED | DELETED
	Old  *corev1.Namespace
	NS   *corev1.Namespace
}

// subBuffer: 구독자 채널 버퍼. 이벤트 유입은 사람이 만드는 네임스페이스 변경
// 빈도라 낮다. 이걸 넘도록 못 읽는 구독자는 죽은 연결로 보고 끊는다.
const subBuffer = 64

type WatchHub struct {
	mu   sync.Mutex
	subs map[chan nsEvent]struct{}
}

// NewWatchHub 는 informer 에 이벤트 핸들러를 등록한 허브를 만든다.
// informer 의 시작(factory.Start)은 호출측 책임이다.
func NewWatchHub(inf cache.SharedIndexInformer) *WatchHub {
	h := &WatchHub{subs: map[chan nsEvent]struct{}{}}
	_, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			if ns := asNamespace(obj); ns != nil {
				h.broadcast(nsEvent{Type: "ADDED", NS: ns})
			}
		},
		UpdateFunc: func(oldObj, newObj any) {
			o, n := asNamespace(oldObj), asNamespace(newObj)
			if n == nil {
				return
			}
			// resync 는 변경이 없어도 Update 를 재통지한다. RV 가 같으면 무시.
			if o != nil && o.ResourceVersion == n.ResourceVersion {
				return
			}
			h.broadcast(nsEvent{Type: "MODIFIED", Old: o, NS: n})
		},
		DeleteFunc: func(obj any) {
			if tomb, ok := obj.(cache.DeletedFinalStateUnknown); ok {
				obj = tomb.Obj
			}
			if ns := asNamespace(obj); ns != nil {
				h.broadcast(nsEvent{Type: "DELETED", NS: ns})
			}
		},
	})
	if err != nil {
		klog.Errorf("[WATCH] informer handler 등록 실패: %v", err)
	}
	return h
}

func asNamespace(obj any) *corev1.Namespace {
	ns, _ := obj.(*corev1.Namespace)
	return ns
}

func (h *WatchHub) Subscribe() chan nsEvent {
	ch := make(chan nsEvent, subBuffer)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *WatchHub) Unsubscribe(ch chan nsEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
}

// broadcast 는 블로킹하지 않는다. 버퍼가 가득 찬 구독자는 이벤트를 더 못 받는
// 상태이므로 채널을 닫아 연결을 끊는다 — 클라이언트(reflector)는 재-list 로
// 복구한다. 여기서 블로킹하면 느린 클라이언트 하나가 informer 콜백을 멈춘다.
func (h *WatchHub) broadcast(e nsEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
			delete(h.subs, ch)
			close(ch)
			klog.Warningf("[WATCH] slow subscriber dropped (buffer %d exceeded)", subBuffer)
		}
	}
}

// visible: 이 네임스페이스가 요청자의 uns 시야에 들어오는가.
// FilterSystem(admin)/FilterByOwner(테넌트)와 반드시 같은 판정이어야 한다.
func visible(ns *corev1.Namespace, isAdmin bool, normalizedUser string) bool {
	if ns == nil || isSystem(ns.Name) {
		return false
	}
	if isAdmin {
		return true
	}
	owner := ns.Labels["live-user"]
	return owner != "" && owner == normalizedUser
}
