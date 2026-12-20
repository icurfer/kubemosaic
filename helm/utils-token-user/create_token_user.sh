#!/usr/bin/env bash
set -euo pipefail

echo "==== 🔐 Kubernetes Token(SA) User 생성 ===="

read -rp "👤 ServiceAccount Name (예: alice-test): " SA_NAME
read -rp "📦 Default Namespace (context에 들어갈 기본 ns): " DEFAULT_NS
read -rp "🧩 ServiceAccount Namespace (기본: live-cli-accounts): " SA_NS_INPUT
read -rp "🏷  Cluster Name (빈칸이면 현재 context에서 자동): " CLUSTER_NAME_INPUT
read -rp "🌐 API Server URL (빈칸이면 현재 kubeconfig에서 자동): " API_SERVER_INPUT

SA_NS="${SA_NS_INPUT:-live-cli-accounts}"

if [[ -z "${SA_NAME}" || -z "${DEFAULT_NS}" ]]; then
  echo "❌ ServiceAccount Name, Default Namespace는 필수입니다."
  exit 1
fi

# 현재 kubeconfig에서 자동 추출(사용자가 입력 안 했을 때)
CURRENT_CONTEXT="$(kubectl config current-context 2>/dev/null || true)"
AUTO_CLUSTER_NAME=""
AUTO_API_SERVER=""
AUTO_CA_B64=""

if [[ -n "${CURRENT_CONTEXT}" ]]; then
  AUTO_CLUSTER_NAME="$(kubectl config view -o jsonpath="{.contexts[?(@.name==\"${CURRENT_CONTEXT}\")].context.cluster}" 2>/dev/null || true)"
  if [[ -n "${AUTO_CLUSTER_NAME}" ]]; then
    AUTO_API_SERVER="$(kubectl config view -o jsonpath="{.clusters[?(@.name==\"${AUTO_CLUSTER_NAME}\")].cluster.server}" 2>/dev/null || true)"
    AUTO_CA_B64="$(kubectl config view --raw -o jsonpath="{.clusters[?(@.name==\"${AUTO_CLUSTER_NAME}\")].cluster.certificate-authority-data}" 2>/dev/null || true)"
  fi
fi

CLUSTER_NAME="${CLUSTER_NAME_INPUT:-$AUTO_CLUSTER_NAME}"
API_SERVER="${API_SERVER_INPUT:-$AUTO_API_SERVER}"
CA_B64="${AUTO_CA_B64}"

if [[ -z "${CLUSTER_NAME}" || -z "${API_SERVER}" || -z "${CA_B64}" ]]; then
  echo "❌ Cluster Name / API Server / CA 정보를 자동으로 못 가져왔습니다."
  echo "   - 현재 kubectl context가 유효한지 확인하거나"
  echo "   - Cluster Name / API Server를 직접 입력해 주세요."
  echo "   - CA는 현재 kubeconfig에 certificate-authority-data가 있어야 합니다."
  exit 1
fi

echo ""
echo "👉 입력 확인"
echo "-----------------------------"
echo " SA Name      : ${SA_NAME}"
echo " SA Namespace : ${SA_NS}"
echo " Context NS   : ${DEFAULT_NS}"
echo " Cluster Name : ${CLUSTER_NAME}"
echo " API Server   : ${API_SERVER}"
echo "-----------------------------"
read -rp "계속 진행할까요? (y/N): " OK
[[ "${OK}" != "y" && "${OK}" != "Y" ]] && echo "🚫 취소됨" && exit 1

BASE_DIR="$(cd "$(dirname "$0")" && pwd)"
OUT_DIR="${BASE_DIR}/users/${SA_NAME}"
mkdir -p "${OUT_DIR}"

KCONF="${OUT_DIR}/${SA_NAME}.kubeconfig"

echo "👉 Ensure namespaces exist (${SA_NS} / default namespace)"
kubectl get ns "${SA_NS}" >/dev/null 2>&1 || kubectl create ns "${SA_NS}" >/dev/null

echo "👉 Create ServiceAccount: ${SA_NAME} (ns: ${SA_NS})"
kubectl get sa "${SA_NAME}" -n "${SA_NS}" >/dev/null 2>&1 || kubectl create sa "${SA_NAME}" -n "${SA_NS}" >/dev/null

echo "👉 Issue token (TokenRequest API)"
# 필요하면 duration 조절 가능 (예: 24h, 168h 등)
TOKEN="$(kubectl create token "${SA_NAME}" -n "${SA_NS}" --duration=2160h)"

echo "👉 Create kubeconfig: ${KCONF}"
cat > "${KCONF}" <<EOF
apiVersion: v1
kind: Config

clusters:
- name: ${CLUSTER_NAME}
  cluster:
    server: ${API_SERVER}
    certificate-authority-data: ${CA_B64}

users:
- name: ${SA_NAME}
  user:
    token: ${TOKEN}

contexts:
- name: ${SA_NAME}@${CLUSTER_NAME}
  context:
    cluster: ${CLUSTER_NAME}
    user: ${SA_NAME}
    namespace: ${DEFAULT_NS}

current-context: ${SA_NAME}@${CLUSTER_NAME}
EOF

chmod 600 "${KCONF}"

echo ""
echo "🎉 Token(SA) user created successfully"
echo "📂 User dir: ${OUT_DIR}"
echo ""
echo "📄 Generated files:"
echo "  - ${SA_NAME}.kubeconfig"
echo ""
echo "💡 RBAC은 kubemosaic-user ClusterRole (Helm)에서 자동 부여됩니다."
echo ""
echo "👉 Test login (권한 반영 확인)"
echo "  kubectl --kubeconfig ${KCONF} auth can-i create namespaces"
echo "  kubectl --kubeconfig ${KCONF} get --raw /apis/aggregation.kubemosaic.example.com || true"
echo ""
echo "👉 Example"
echo "  kubectl --kubeconfig ${KCONF} get pods -n ${DEFAULT_NS}"
