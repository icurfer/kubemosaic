# kubemosaic

공유 Kubernetes 클러스터를 위한 네임스페이스 멀티테넌시 애드온입니다. 각 테넌트를 ServiceAccount로 식별하고, 테넌트가 만든 네임스페이스의 소유권과 접근 권한을 관리합니다.

- **Admission Webhook**은 테넌트가 네임스페이스를 만들 때 소유자 라벨을 붙이고, 수정·삭제 요청에 소유권 규칙을 적용합니다.
- **RBAC Controller**는 해당 ServiceAccount에 필요한 `Role`과 `RoleBinding`을 자동으로 설정합니다.
- **Aggregated API**는 소유한 네임스페이스를 조회하고 관리하는 `UserNamespace`(`uns`)와 읽기 전용 노드 목록 `WorkerNode`(`wno`)를 제공합니다.

## 아키텍처

```mermaid
flowchart TB
    accTitle: kubemosaic 아키텍처
    accDescr: Kubernetes API 서버에 연결된 Admission Webhook, Aggregated API, RBAC Controller가 테넌트별 네임스페이스와 접근 권한을 관리합니다.

    tenant["테넌트<br/>kubectl · ServiceAccount"]
    kube["Kubernetes API 서버"]

    subgraph mosaic["kubemosaic 서버"]
        admission["Admission Webhook<br/>생성 시 소유자 라벨 주입<br/>수정·삭제 요청 검증"]
        tenantAPI["Aggregated API<br/>UserNamespace (uns)<br/>WorkerNode (wno)"]
        rbac["RBAC Controller<br/>소유자에 Role · RoleBinding 부여"]
    end

    tenant -->|kubectl 요청| kube
    kube <-->|Namespace 변경 심사| admission
    kube <-->|APIService 요청 전달 및 리소스 조회·변경| tenantAPI
    kube <-->|Namespace 변경 감시 및 권한 반영| rbac
```

## 빠른 시작

Go 1.25 이상에서 빌드하고 단위 테스트를 실행합니다.

```sh
make build
go test ./...
helm lint helm/kubemosaic
```

amd64 kind 테스트 클러스터에서 소스로 만든 이미지를 사용하려면 다음을 실행합니다.

```sh
make docker-build IMG="kubemosaic-server:$(cat VERSION)"
kind load docker-image "kubemosaic-server:$(cat VERSION)" --name my-test-cluster
helm upgrade --install kubemosaic ./helm/kubemosaic \
  --kube-context kind-my-test-cluster \
  --namespace kube-system
```

Aggregated API 그룹은 `aggregation.kubemosaic.example.com/v1`입니다.

다른 클러스터에 설치할 때는 해당 클러스터에서 가져올 수 있는 이미지 주소와 태그를 `image.repository` 및 `image.tag`로 지정합니다. [Helm 설정](helm/kubemosaic/guide.md)을 참고하세요.

## 사용

관리자는 [ServiceAccount 발급 스크립트](helm/utils-token-user/create_token_user.sh)를 실행해 테넌트용 kubeconfig를 만들 수 있습니다. 테넌트는 다음과 같이 사용합니다.

```sh
kubectl --kubeconfig ./tenant.kubeconfig create namespace tenant-workspace
kubectl --kubeconfig ./tenant.kubeconfig get uns
kubectl --kubeconfig ./tenant.kubeconfig get wno
kubectl --kubeconfig ./tenant.kubeconfig delete uns tenant-workspace
```

테넌트는 자신이 만든 네임스페이스를 관리하며, 관리자에게는 전체 네임스페이스가 보입니다. [테넌트 권한 검증 절차](test/README.md)에서 두 계정으로 소유권을 확인할 수 있습니다.

## 라이선스

MIT
