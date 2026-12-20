#!/usr/bin/env bash
#
# 테넌트 권한 매트릭스 검증. 두 테넌트(A/B)로 소유권 격리까지 실증한다.
#
# 사전 준비 (계정이 없으면):
#   cd helm/utils-token-user
#   ./create_token_user.sh      # SA Name=wtest-a, Default Namespace=wt-a, 나머지 엔터
#   ./create_token_user.sh      # SA Name=wtest-b, Default Namespace=wt-b
#   cp users/wtest-{a,b}/*.kubeconfig ../../test/kubeconfigs/
#
# 실행:  bash test/run-permission-tests.sh
# 결과 기록: test/results-YYYYMMDD.md
set -uo pipefail

cd "$(dirname "$0")"
KA="--kubeconfig kubeconfigs/wtest-a.kubeconfig"
KB="--kubeconfig kubeconfigs/wtest-b.kubeconfig"
PASS=0; FAIL=0

chk() { # chk "<설명>" "<기대: allow|deny>" <명령...>
  local desc="$1" want="$2"; shift 2
  local out rc
  out="$("$@" 2>&1)"; rc=$?
  local got="allow"; [ $rc -ne 0 ] && got="deny"
  if [ "$got" = "$want" ]; then
    printf '  ✅ %-58s (%s)\n' "$desc" "$got"; PASS=$((PASS+1))
  else
    printf '  ❌ %-58s (기대 %s, 실제 %s)\n' "$desc" "$want" "$got"; FAIL=$((FAIL+1))
    printf '     %s\n' "$(echo "$out" | tail -1)"
  fi
}

echo "== 0. 신원"
for u in a b; do
  eval "K=\$K${u^^}"
  echo "  wtest-$u : $(kubectl $K auth whoami -o jsonpath='{.status.userInfo.username}' 2>/dev/null)"
done

echo "== 1. RBAC 층 — 테넌트는 Namespace 를 직접 수정/삭제할 수 없다"
for v in create update patch delete; do
  printf '  namespaces %-7s : %s\n' "$v" "$(kubectl $KA auth can-i $v namespaces 2>/dev/null)"
done

echo "== 2. Mutating Webhook — NS 생성 시 소유자 라벨 주입"
# 네임스페이스 삭제는 비동기다. 직전 실행분이 Terminating 이면 재생성이 실패하고
# 이후 검증이 줄줄이 오탐(FAIL)으로 나온다 — 사라질 때까지 기다린 뒤 만든다.
for n in wt-a wt-b; do
  for _ in $(seq 1 30); do
    kubectl get ns "$n" >/dev/null 2>&1 || break
    sleep 2
  done
done
kubectl $KA create ns wt-a >/dev/null 2>&1
kubectl $KB create ns wt-b >/dev/null 2>&1
for n in wt-a wt-b; do
  kubectl get ns "$n" >/dev/null 2>&1 \
    || { echo "  ❌ $n 생성 실패 — 이후 검증을 신뢰할 수 없다"; exit 1; }
done
# RBAC Controller(informer)가 Role/RoleBinding 을 만들 때까지 대기
for _ in $(seq 1 15); do
  kubectl -n wt-a get role live-user-role >/dev/null 2>&1 && break
  sleep 1
done
for n in wt-a wt-b; do
  echo "  $n → live-user=$(kubectl get ns $n -o jsonpath='{.metadata.labels.live-user}' 2>/dev/null)"
done

echo "== 3. RBAC Controller — NS 안에 Role/RoleBinding 자동 생성"
kubectl -n wt-a get role live-user-role >/dev/null 2>&1 \
  && echo "  ✅ live-user-role 생성됨" || echo "  ❌ live-user-role 없음"

echo "== 4. 소유권 격리 (uns 핸들러가 실질 검문소)"
chk "B 가 A 소유 NS 수정"        deny  kubectl $KB patch uns wt-a --type=merge -p '{"metadata":{"labels":{"intruder":"yes"}}}'
chk "A 가 자기 NS 수정"          allow kubectl $KA patch uns wt-a --type=merge -p '{"metadata":{"labels":{"team":"alpha"}}}'
chk "B 가 A 소유 NS 삭제"        deny  kubectl $KB delete uns wt-a

echo "== 5. 보호 라벨은 덮어쓸 수 없다"
kubectl $KA patch uns wt-a --type=merge \
  -p '{"metadata":{"labels":{"live-user":"sa-live-cli-accounts.wtest-b"}}}' >/dev/null 2>&1
own="$(kubectl get ns wt-a -o jsonpath='{.metadata.labels.live-user}')"
[ "$own" = "sa-live-cli-accounts.wtest-a" ] \
  && { echo "  ✅ live-user 보존됨 ($own)"; PASS=$((PASS+1)); } \
  || { echo "  ❌ live-user 가 바뀌었다 ($own)"; FAIL=$((FAIL+1)); }

echo "== 6. 목록 격리"
echo "  A 가 보는 uns: $(kubectl $KA get uns --no-headers 2>/dev/null | awk '{print $1}' | tr '\n' ' ')"
echo "  B 가 보는 uns: $(kubectl $KB get uns --no-headers 2>/dev/null | awk '{print $1}' | tr '\n' ' ')"

echo "== 7. 시스템 오퍼레이터는 Namespace UPDATE 를 통과해야 한다 (v0.2.0 회귀 검증)"
for sa in tigera-operator:tigera-operator gpu-operator:gpu-operator; do
  for ns in calico-system default; do
    chk "$sa → $ns" allow sh -c "kubectl get ns $ns -o yaml | kubectl replace --dry-run=server -f - --as=system:serviceaccount:$sa"
  done
done

echo "== 정리"
kubectl $KA delete uns wt-a >/dev/null 2>&1
kubectl $KB delete uns wt-b >/dev/null 2>&1

echo
echo "PASS=$PASS  FAIL=$FAIL"
[ "$FAIL" -eq 0 ] || exit 1
