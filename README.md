# kubemosaic

공유 Kubernetes 클러스터를 위한 네임스페이스 멀티테넌시 애드온입니다. 각 테넌트를 ServiceAccount로 식별하고, 테넌트가 만든 네임스페이스의 소유권과 접근 권한을 관리합니다.

- **Admission Webhook**은 테넌트가 네임스페이스를 만들 때 소유자 라벨을 붙이고, 수정·삭제 요청에 소유권 규칙을 적용합니다.
- **RBAC Controller**는 해당 ServiceAccount에 필요한 `Role`과 `RoleBinding`을 자동으로 설정합니다.
- **Aggregated API**는 소유한 네임스페이스를 조회하고 관리하는 `UserNamespace`(`uns`)와 읽기 전용 노드 목록 `WorkerNode`(`wno`)를 제공합니다.

## 아키텍처

```mermaid
flowchart TB
    accTitle: kubemosaic 아키텍처
    accDescr: 테넌트와 관리자 요청을 Kubernetes API 서버가 인가합니다. kubemosaic은 API 확장과 웹훅을 제공하고, 작업 네임스페이스의 소유자에게 권한을 부여합니다.

    tenant["테넌트 ServiceAccount<br/>live-cli-accounts / alice"]
    admin["관리자·시스템 계정"]

    subgraph kube["Kubernetes API 서버"]
        auth["RBAC 인가"]
        route["APIService"]
        admission["Admission 체인"]
        auth -->|uns · wno| route
        auth -->|Namespace 변경| admission
    end

    subgraph mosaic["kubemosaic 서버 · 기본 HTTPS 8443"]
        tenantAPI["Aggregated API<br/>UserNamespace<br/>WorkerNode"]
        mutate["Mutating Webhook<br/>소유자 라벨 주입"]
        validate["Validating Webhook<br/>수정·삭제 검증"]
        rbac["RBAC Controller<br/>Namespace Informer"]
    end

    ns[("작업 Namespace<br/>live-user · project-name")]
    role[("Role · RoleBinding<br/>작업 Namespace에 저장")]

    tenant -->|kubectl 요청| auth
    admin -->|Namespace 관리| auth
    route --> tenantAPI
    admission <-->|CREATE| mutate
    admission <-->|UPDATE · DELETE| validate
    admission -->|허용 후 반영| ns
    tenantAPI -->|uns 소유권 확인| ns
    ns -.->|변경 이벤트| rbac
    rbac -->|소유자 권한 동기화| role
```

Aggregated API와 RBAC Controller는 Kubernetes API 서버를 통해 리소스를 읽거나 변경합니다. `uns`는 소유한 네임스페이스를 조회하고 관리하는 API이고, `wno`는 워커 노드를 읽기 전용으로 제공합니다.

### ServiceAccount와 `live-user`

계정 발급 스크립트는 기본적으로 `live-cli-accounts`에 테넌트용 ServiceAccount를 생성합니다. 발급할 때 계정을 보관할 네임스페이스와 kubeconfig의 기본 작업 네임스페이스를 따로 지정할 수 있습니다.

예를 들어 `live-cli-accounts`의 ServiceAccount `alice`가 작업 네임스페이스 `my-app`을 생성하면 다음과 같이 연결됩니다.

| 항목 | 예시 |
|---|---|
| ServiceAccount가 있는 곳 | `live-cli-accounts/alice` |
| Kubernetes가 인식하는 요청자 | `system:serviceaccount:live-cli-accounts:alice` |
| `my-app`의 소유자 라벨 | `live-user=sa-live-cli-accounts.alice` |
| `my-app`의 프로젝트 라벨 | `project-name=my-app` |
| `my-app`에 생성되는 권한 | `live-user-role`, `live-user-binding` |

RBAC Controller는 `live-user` 라벨을 읽어 계정의 네임스페이스와 이름을 복원합니다. `my-app`의 `live-user-binding`은 `live-cli-accounts/alice`를 주체로 연결하므로, 계정은 `live-cli-accounts`에 있으면서 `my-app`의 리소스를 관리할 수 있습니다. `uns` API도 같은 소유자 라벨로 네임스페이스 접근 범위를 확인합니다.

Mutating Webhook은 테넌트의 생성 요청을 처리할 때 `live-user`를 인증된 요청자의 값으로 설정합니다. `uns` 전체 관리 권한은 `kubernetes-admin`과 `system:masters` 그룹으로 제한합니다. 시스템 계정 예외는 Namespace 웹훅에 적용합니다.

### 테넌트의 생성과 삭제

```mermaid
sequenceDiagram
    autonumber
    participant T as 테넌트 alice
    participant K as Kubernetes API 서버
    participant M as kubemosaic

    Note over T,M: 작업 Namespace 생성
    T->>K: kubectl create namespace my-app
    K->>K: RBAC으로 생성 권한 확인
    K->>M: Mutating Webhook 호출
    M-->>K: live-user와 project-name 라벨 패치
    K->>K: Namespace 저장
    K-->>M: Namespace 변경 이벤트 전달
    M->>K: my-app에 Role과 RoleBinding 생성

    Note over T,M: Namespace 직접 삭제
    T->>K: kubectl delete namespace my-app
    K-->>T: 기본 테넌트 RBAC에서 거부

    Note over T,M: UserNamespace를 통한 삭제
    T->>K: kubectl delete uns my-app
    K->>M: APIService로 삭제 요청 전달
    M->>M: live-user와 요청자를 비교
    alt 소유자 일치
        M->>K: 서버 ServiceAccount로 Namespace 삭제 요청
        K->>M: Validating Webhook 호출
        M-->>K: 시스템 계정 요청 허용
        K-->>M: Namespace 삭제 요청 접수
        M-->>K: UserNamespace 삭제 응답
        K-->>T: 삭제 결과 전달
    else 다른 테넌트의 Namespace
        M-->>K: 소유자 불일치로 거부
        K-->>T: 거부 결과 전달
    end
```

### Validating Webhook의 판정

아래 흐름은 Kubernetes RBAC을 통과해 Validating Webhook까지 도달한 `Namespace` 수정·삭제 요청에 적용됩니다.

```mermaid
flowchart TD
    request(["Namespace UPDATE · DELETE"]) --> system{"관리자·시스템 계정?"}
    system -->|예| adminAllow["요청 허용"]
    system -->|아니오| protected{"보호 Namespace?"}
    protected -->|예| protectedDeny["수정·삭제 거부"]
    protected -->|아니오| operation{"작업 종류"}
    operation -->|DELETE| deleteDeny["직접 삭제 거부<br/>uns 사용 안내"]
    operation -->|UPDATE| labeled{"live-user 라벨이 있나?"}
    labeled -->|아니오| unlabeledAllow["수정 허용"]
    labeled -->|예| owner{"요청자가 소유자인가?"}
    owner -->|예| ownerAllow["수정 허용"]
    owner -->|아니오| ownerDeny["수정 거부"]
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
