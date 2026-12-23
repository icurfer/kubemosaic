# kubeMosaic Helm Chart Guide

## 배포

기본값은 클러스터 노드에 준비된 로컬 이미지를 사용합니다. 이미지 준비는 [빠른 시작](../../README.md#빠른-시작)을 참고하세요. 외부 레지스트리를 쓰는 경우 `image.repository`와 `image.tag`를 지정합니다.

```bash
# 기본 배포
helm install kubemosaic ./kubemosaic -n kube-system

# 커스텀 값으로 배포
helm install kubemosaic ./kubemosaic -n kube-system \
  --set image.repository=registry.example.com/kubemosaic-server \
  --set image.tag=0.3.6

# values 파일로 배포
helm install kubemosaic ./kubemosaic -n kube-system -f my-values.yaml
```

## 업그레이드

```bash
helm upgrade kubemosaic ./kubemosaic -n kube-system
```

## 삭제

```bash
helm uninstall kubemosaic -n kube-system
```

## 주요 설정

| 파라미터 | 기본값 | 설명 |
|---------|--------|------|
| `namespace` | `kube-system` | 배포 네임스페이스 |
| `image.repository` | `kubemosaic-server` | 이미지 저장소 |
| `image.tag` | `0.3.6` | 이미지 태그 |
| `server.replicas` | `1` | 레플리카 수 |
| `server.port` | `8443` | 서버 포트 |
| `webhook.failurePolicy` | `Ignore` | 웹훅 실패 정책 |

## TLS 인증서

### 자동 생성 (기본값, `tls.autoGenerate: true`)

차트가 설치 시 CA / 서버 인증서를 직접 발급하여 `kubemosaic-tls` Secret 으로 저장합니다.

- **CA 유효기간**: 10년 (3650일)
- **서버 인증서 유효기간**: 10년 (3650일)
- 동일한 `caBundle` 이 Secret / APIService / Mutating·Validating Webhook 에 자동 주입됩니다.

**Secret 재사용 정책**: `helm upgrade` 시 기존 `kubemosaic-tls` Secret 이 있으면 그대로 재사용합니다. 인증서 회전을 방지하여 업그레이드 중 서비스 중단을 막기 위함입니다.

### 인증서 강제 갱신

유효기간 변경(예: 1년 → 10년) 또는 키 회전이 필요한 경우, 기존 Secret 을 삭제한 뒤 업그레이드해야 새 인증서가 발급됩니다.

```bash
kubectl delete secret kubemosaic-tls -n kube-system
helm upgrade kubemosaic ./kubemosaic -n kube-system
```

> ⚠️ Secret 을 삭제하면 새 CA 가 발급되므로, APIService / Webhook 의 `caBundle` 도 자동으로 갱신될 때까지(즉 `helm upgrade` 완료 시점까지) 잠시 요청 실패가 발생할 수 있습니다.

### 외부 인증서 사용 (`tls.autoGenerate: false`)

1. values.yaml 에 `tls.autoGenerate: false` 설정
2. `tls.crt`, `tls.key`, `tls.ca` 를 PEM 문자열로 채움
3. `helm upgrade kubemosaic ./kubemosaic -n kube-system` 실행
