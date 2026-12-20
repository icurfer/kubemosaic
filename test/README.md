# 테넌트 권한 검증

kubemosaic이 설치된 테스트 클러스터에서 서로 다른 두 ServiceAccount로 네임스페이스 소유권을 검증합니다.

1. `helm/utils-token-user`에서 `bash create_token_user.sh`를 두 번 실행합니다. ServiceAccount 이름은 각각 `wtest-a`, `wtest-b`, 기본 네임스페이스는 `wt-a`, `wt-b`로 지정합니다.
2. 테스트 스크립트가 네임스페이스를 만들 수 있도록, 발급 단계에서 생성된 `wt-a`와 `wt-b`는 비어 있는 테스트용 네임스페이스인 경우 삭제합니다.
3. 생성된 `wtest-a.kubeconfig`와 `wtest-b.kubeconfig`를 `test/kubeconfigs/`에 복사합니다.
4. 저장소 루트에서 `bash test/run-permission-tests.sh`를 실행합니다.

스크립트는 `wt-a`와 `wt-b`를 만들고 삭제합니다. 관리자 kubectl의 현재 컨텍스트와 두 kubeconfig가 같은 테스트 클러스터를 가리키는지 확인하세요. 생성된 kubeconfig에는 인증 토큰이 들어 있으므로 로컬에 보관하세요.
