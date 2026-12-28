# drainsim

노드를 drain하기 전에 어떤 Pod의 eviction이 PodDisruptionBudget(PDB) 때문에 거절되는지, 그 근거와 함께 설명하는 kubectl 플러그인입니다. `kubectl drainsim <node>`로 실행합니다.

## 목적

대상 노드의 Pod와 PDB를 연결해 판단 근거를 보여 주는 것이 목표입니다. 클러스터는 조회만 하며, 실제 drain은 별도의 재현 환경에서 검증합니다. `kubectl drain --dry-run=server`와의 차이와 판단 규칙은 [설계와 범위](docs/design.md)에 있습니다.

---

## 빌드와 실행

Go와 kubectl을 준비하고 저장소 루트에서 빌드합니다. Go 버전과 개발 도구는 [개발 환경](docs/development.md)을 따릅니다.

Bash (Linux 또는 macOS):

```bash
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/kubectl-drainsim" ./cmd/kubectl-drainsim
export PATH="$HOME/.local/bin:$PATH"
```

PowerShell (Windows):

```powershell
$drainsimBin = Join-Path $env:LOCALAPPDATA "drainsim\bin"
New-Item -ItemType Directory -Path $drainsimBin -Force | Out-Null
go build -o (Join-Path $drainsimBin "kubectl-drainsim.exe") ./cmd/kubectl-drainsim
$env:PATH = "$drainsimBin;$env:PATH"
```

위 PATH 설정은 현재 터미널에 적용됩니다. 새 터미널에서도 실행하려면 해당 디렉터리를 PATH에 등록합니다.

```sh
kubectl drainsim worker-1
kubectl drainsim worker-1 -o json
kubectl drainsim worker-1 --kubeconfig ./kubeconfig --context my-context
kubectl drainsim worker-1 --force
kubectl drainsim --force worker-1 --delete-emptydir-data=false -o json
kubectl drainsim worker-1 --ignore-daemonsets=false
```

기본 출력은 표이며 `-o json`으로 JSON을 선택합니다. `--kubeconfig`와 `--context`는 `drainsim` 뒤에 쓰며, 노드 이름 뒤에도 둘 수 있습니다. 생략하면 기존 kubeconfig 선택 규칙(`KUBECONFIG` 또는 기본 `~/.kube/config`)과 현재 context를 사용합니다.

drainsim은 클러스터를 조회만 합니다. 실제 drain에 사용할 조건에 맞춰 노드 이름 앞이나 뒤에 `--force`, `--delete-emptydir-data`, `--ignore-daemonsets`를 지정할 수 있습니다.

- `--force`의 기본값은 `false`입니다. 켜면 컨트롤러가 없거나 소유자 DaemonSet이 삭제된 Pod도 나머지 필터와 PDB 규칙에 따라 분석합니다.
- `--delete-emptydir-data`의 기본값은 drainsim에서 `true`, `kubectl drain`에서 `false`입니다. 실제 drain에 이 옵션을 붙이지 않을 때는 `kubectl drainsim worker-1 --delete-emptydir-data=false`로 분석합니다.
- `--ignore-daemonsets`의 기본값은 drainsim에서 `true`, `kubectl drain`에서 `false`입니다. 실제 drain에 이 옵션을 붙이지 않을 때는 `kubectl drainsim worker-1 --ignore-daemonsets=false`로 분석합니다. 이때 소유자 DaemonSet이 존재하는 Pod는 `--force`를 켜도 `needs-flag`로 분류합니다.

분석 결과는 표준 출력에 씁니다. `blocked` 같은 판정도 정상 분석 결과이므로 조회와 출력이 완료되면 종료 코드는 0입니다. 설정, 조회 또는 출력 오류는 표준 오류에 쓰고 0이 아닌 종료 코드로 끝납니다.

## 조회 권한

kubeconfig의 실행 주체에는 다음 권한이 필요합니다. 권한 오류나 통신 오류가 발생하면 분석을 중단합니다.

| API 그룹 | 리소스 | 동작 | 범위 |
| --- | --- | --- | --- |
| 코어 (`""`) | `nodes` | `get` | 대상 노드, 클러스터 범위 |
| 코어 (`""`) | `pods` | `list` | 모든 네임스페이스 |
| `apps` | `daemonsets` | `get` | 대상 Pod의 소유자 DaemonSet이 있는 네임스페이스 |
| `policy` | `poddisruptionbudgets` | `list` | 대상 Pod가 있는 네임스페이스 |

이 권한만 담은 ClusterRole 예제는 [clusterrole.yaml](docs/examples/clusterrole.yaml)입니다. 대상 Pod가 있는 네임스페이스는 노드마다 달라 미리 정할 수 없으므로, ClusterRoleBinding으로 연결해 모든 네임스페이스의 조회를 허용합니다.

아래 명령은 ClusterRole과 ClusterRoleBinding을 만들 수 있는 관리자 계정으로 저장소 루트에서 실행합니다. 먼저 `drainsim` 역할을 가리키는 기존 연결이 남아 있는지 확인합니다.

```sh
kubectl get clusterrolebindings,rolebindings --all-namespaces -o wide
```

`ROLE` 열에 `ClusterRole/drainsim`이 있으면 역할을 만드는 즉시 그 연결의 계정에도 조회 권한이 생깁니다. 의도하지 않은 연결이 없으면 예제로 ClusterRole을 만듭니다.

```sh
kubectl create -f docs/examples/clusterrole.yaml
```

의도하지 않은 연결이 있거나 `AlreadyExists` 오류가 나면 기존 역할을 덮어쓰거나 계정에 연결하지 않습니다. 예제의 `metadata.name`과 아래 명령의 바인딩 이름 및 `--clusterrole`을 위 `ROLE` 열에도 없는 새 이름 하나로 바꿔 진행합니다.

이어서 실행 주체의 종류에 맞는 명령 하나로 연결합니다. `alice`, `drainsim-users`, `ops:drainsim`은 실제 사용자, 그룹, `네임스페이스:ServiceAccount`로 바꿉니다.

```sh
# 사용자
kubectl create clusterrolebinding drainsim --clusterrole=drainsim --user=alice
# 그룹
kubectl create clusterrolebinding drainsim --clusterrole=drainsim --group=drainsim-users
# ServiceAccount
kubectl create clusterrolebinding drainsim --clusterrole=drainsim --serviceaccount=ops:drainsim
```

RBAC 권한은 합산됩니다. 이미 관리자 역할이 있는 계정은 이 ClusterRole을 연결해도 권한이 줄지 않으므로, 다른 역할이 없는 계정에 연결합니다.

폐기 가능한 kind 환경에서의 실행과 실제 drain 비교는 [로컬 Kubernetes 검증](docs/local-cluster.md)을 따릅니다.

---

## 개발과 테스트

- [개발 환경](docs/development.md): 저장소 준비, 필요한 도구, 로컬 검사
- [테스트 기준](docs/testing.md): 클러스터 없는 테스트와 실제 동작 검증의 구분
- [로컬 Kubernetes 검증](docs/local-cluster.md): kind에서 PDB 차단 사례 재현
- [drain 옵션별 비교](docs/drain-options.md): kind에서 세 가지 drain 옵션의 조합을 실제 drain과 비교
- [설계와 범위](docs/design.md): 해결할 문제, 판단 규칙, 결과 형식

---

## 협업

이 저장소는 팀 프로젝트이며 외부 기여는 받지 않습니다. 작업 제안과 구현 범위는 [Issues](https://github.com/drainsim-project/kube-drainsim/issues)에서 논의하고, 담당자, 진행 상태, 완료 여부도 이슈에서 관리합니다.

작업 절차와 코드 리뷰, 필수 검사 기준은 [협업 안내](.github/CONTRIBUTING.md)에 있습니다.

---

## 라이선스

[Apache License 2.0](LICENSE)
