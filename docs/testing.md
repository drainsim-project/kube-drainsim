# 테스트 기준

변경을 검증할 때 어떤 테스트를 고르고 무엇을 확인하는지 설명합니다. 결과는 [설계 문서의 정확성 기준](design.md#정확성-기준)으로 판단합니다.

## 테스트의 구분

| 종류 | 확인하는 내용 | 실제 클러스터 |
| --- | --- | --- |
| 분석 단위 테스트 | 주어진 Pod와 PDB 상태의 매칭, 판단 근거, `undetermined` 처리 | 필요 없음 |
| 출력 테스트 | 터미널과 JSON 출력, 오류 처리 | 필요 없음 |
| 조회 코드 테스트 | API 요청과 응답 처리, 주입한 오류에 대한 동작 | fake client로 일부 확인 |
| 실제 동작 비교 | PDB, eviction, drain의 실제 결과와 분석의 일치 | 필요 |

일반 `go test`는 실제 클러스터에 접속하지 않아야 합니다. 클러스터가 필요한 통합 테스트는 그 테스트를 추가하는 PR에서 실행 방법과 함께 분리합니다.

실제 API 서버의 처리, PDB 상태 갱신, eviction과 재배치 동작에 영향을 주는 변경은 kind에서 확인합니다. 로컬 검사 명령과 옵션은 [개발 환경](development.md#로컬-검사)에 있습니다.

## 예시 데이터와 fake client

`go test ./internal/analyze`는 PDB 상태의 세대 갱신 지연, 음수 예산,
`disruptedPods` 2,000개·2,001개 경계와 `DisruptionAllowed`의 `SyncFailed`를 검증합니다.
eviction 승인 직후의 예산 선차감에 따른 수치 차이만으로는 오류로 분류하지 않습니다.
예산 판단은 원래 `disruptionsAllowed`가 0이면 `desiredHealthy`와 `expectedPods`를 비교해
`blocked`와 `no-budget`을 구분하고, 양수이면 같은 PDB를 공유하는 Pod가 남은 예산을 나눠 쓰며
다 쓴 뒤의 Pod는 `no-budget`으로 분류하는지 검증합니다. PDB는 네임스페이스와 이름으로 구분합니다.
연결 테스트는 Ready 정책 예외가 상태 검사보다 우선하고, 앞선 검사에서 결과가 정해진 Pod는
예산을 쓰지 않는지 확인합니다. 예산은 Pod의 네임스페이스와 이름순으로 배분하되 결과는 입력 순서를
유지하며, 같은 Snapshot을 다시 분석해도 결과가 같고 입력이 바뀌지 않는지도 확인합니다.
이 테스트는 메모리 내 입력을 사용하며 실제 PDB 컨트롤러 갱신이나 eviction 동작을 검증하지 않습니다.

`internal/collect.Pods`는 대상 노드의 Pod 전체와 종료되지 않은 Pod의 소유자 DaemonSet을
조회해 `analyze.Snapshot`을 반환합니다. PDB 조회는 포함하지 않으므로 PDB 분석 전에
별도로 채워야 합니다. DaemonSet이 NotFound여도 Pod는 유지하며, 다른 조회 오류는
부분 Snapshot을 사용하지 않도록 호출자에게 반환합니다.

`go test ./internal/collect`는 fake client에 기록된 전체 네임스페이스 Pod 조회 요청과
`spec.nodeName` 조건, 소유자 조회 대상과 중복 제거, NotFound 및 조회 오류 처리를 검증합니다.
실제 API 서버의 필터링이나 drain 동작을 검증하는 테스트는 아닙니다.

`internal/collect.PDBs`는 대상 Pod가 속한 네임스페이스별로 PDB를 한 번씩 조회합니다.
fake client 테스트로 조회 범위와 중복 제거, 빈 Pod 목록의 조회 생략, 빈 네임스페이스 거부,
PDB 필드 보존과 조회 실패 시 부분 결과를 반환하지 않는지 확인합니다.
PDB가 없는 경우는 빈 결과로 성공하며, 실제 API 서버의 권한 검사는 검증하지 않습니다.

- 예시 데이터는 해당 테스트 패키지의 `testdata/`에 둡니다. 판단에 쓰는 필드와 상태만 넣고, 어떤 상황인지 테스트 이름이나 주석으로 밝힙니다.
- PDB 상태(`disruptionsAllowed`, `currentHealthy` 등)를 직접 적었다면 그 값은 컨트롤러가 계산한 결과가 아니라 테스트의 전제입니다.
- `client-go`의 fake client는 API 서버의 기본값 적용, 검증, 컨트롤러 동작을 흉내 내지 않습니다. fake client로는 매칭과 판단 로직까지만 확인하고, 실제 PDB와 drain 동작은 kind에서 확인합니다.

## 실제 동작 비교

[로컬 Kubernetes 검증](local-cluster.md)의 kind 환경에서 다음 순서로 확인합니다.

1. 분석 시점의 Pod 배치와 Ready 상태, PDB 상태를 확인합니다.
2. drain 전에 drainsim의 분석 결과와 근거를 기록합니다.
3. 실제 drain을 실행하고 종료 코드, eviction 거절 메시지, Pod 상태를 확인합니다.
4. drain 성공과 대체 Pod의 Ready는 따로 확인합니다. 실제 요청을 처리하는 워크로드를 검증할 때는 서비스 가용성도 별도로 확인합니다. 기본 `pause` 예제는 요청을 처리하지 않으므로 서비스 가용성 검사에서 제외합니다.
5. 예상과 실제의 차이를 정확성 기준의 분류로 기록합니다.

사용한 도구 버전과 manifest, 분석 결과, 실제 결과와 로그를 PR 본문의 검증 항목([PR 템플릿](../.github/PULL_REQUEST_TEMPLATE.md))에 남깁니다.

## 참고

- [client-go fake client](https://pkg.go.dev/k8s.io/client-go/testing)
- [kubectl drain](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_drain/)
