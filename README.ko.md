# drainsim

[English](README.md) | 한국어

노드를 drain하기 전에 어떤 Pod의 eviction이 PodDisruptionBudget(PDB) 때문에 거절되는지, 그 근거와 함께 설명하는 kubectl 플러그인입니다. `kubectl drainsim <node>`로 실행합니다. 클러스터는 조회만 하며 drain, cordon, 설정 변경은 하지 않습니다.

## 출력 예시

```text
$ kubectl drainsim worker-1
NAMESPACE    POD               RESULT        REASON
shop         web-6d4f9c-abcde  evictable     PDB web: disruptionsAllowed=1
shop         web-6d4f9c-fghij  no-budget     PDB web: disruptionsAllowed=1, budget used by web-6d4f9c-abcde
payment      api-0             blocked       PDB api: disruptionsAllowed=0, desiredHealthy=1 >= expectedPods=1
kube-system  kube-proxy-x2k9q  skipped       DaemonSet (--ignore-daemonsets)
ops          debug             needs-flag    no controller (--force)
batch        report-7xk2p      undetermined  PDB report: status.observedGeneration=2 < metadata.generation=3
```

| 결과 | 의미 |
| --- | --- |
| `evictable` | 지금 eviction이 허용됨 |
| `no-budget` | 현재 PDB 예산이 부족해 eviction이 거절됨 |
| `blocked` | PDB 설정 때문에 eviction이 거절됨. 정상 Pod가 `expectedPods`만큼 있어도 예산이 0이거나, PDB가 2개 이상 걸림 |
| `needs-flag` | 표시한 `kubectl drain` 옵션이 없으면 drain이 Pod를 퇴거하기 전에 중단됨 |
| `skipped` | drain이 건드리지 않음 |
| `undetermined` | PDB 오류 상태이거나 판단할 근거가 부족함 |

- 판정은 Pod마다 따로 내립니다. `needs-flag`인 Pod가 하나라도 있으면 실제 drain은 어떤 Pod도 퇴거시키기 전에 중단됩니다.
- `evictable`은 PDB가 막지 않는다는 뜻일 뿐, 전체 drain의 성공이나 서비스 가용성을 보장하지 않습니다.
- `no-budget`과 `blocked`는 지금 거절되는 근거를 설명합니다. 예산이 언제 회복될지는 판단하지 않습니다.

자세한 판단 규칙과 JSON 출력 예시는 [설계와 범위](docs/design.md)에 있습니다.

---

## 서버 dry-run과의 차이

`kubectl drain --dry-run=server`도 PDB를 확인합니다. 다만 어떤 PDB가 왜 막는지는 알려 주지 않고, 조회 외의 권한도 필요합니다.

| 조건 | `kubectl drain --dry-run=server` | `kubectl drainsim` |
| --- | --- | --- |
| 처음부터 PDB 허용량이 0일 때 | HTTP 429가 계속되면 기본 5초 간격으로 재시도. `--timeout`이 없으면 끝나지 않을 수 있음. 기본 오류 출력에 PDB 이름 없음 | 재시도 없이 PDB 이름과 판단 수치 표시 |
| 조회 외에 필요한 권한 | 노드를 새로 cordon할 때 `nodes`의 `patch`, 퇴거를 요청할 때 `pods/eviction`의 `create` | 없음. [조회 권한](#조회-권한)의 ClusterRole로 실행 |

이 표와 다음 표는 모두 `--ignore-daemonsets --delete-emptydir-data --force=false`를 기준으로 합니다.

### PDB 하나를 공유하는 Pod

같은 노드의 Ready Pod 2개가 PDB 하나(`disruptionsAllowed=1`)를 공유할 때의 결과입니다.

| 비교 대상 | 예산 회복 전 결과 | 남은 허용량 |
| --- | --- | --- |
| 서버 dry-run | 2건 승인(HTTP 201) | 1 |
| drainsim | `evictable` 1개, `no-budget` 1개. 예산을 먼저 배분한 Pod 이름 표시 | 1 |
| 실제 drain | 1건 승인(HTTP 201), 1건 거절(HTTP 429) | 0 |

서버 dry-run은 각 요청을 따로 평가하고 예산 차감을 저장하지 않으므로 두 Pod를 모두 승인합니다. 실제 drain에서는 먼저 승인된 요청이 예산을 쓰므로, 나머지 요청은 예산이 회복될 때까지 거절됩니다.

drainsim은 예산을 Pod 이름순으로 배분하므로 실제로 먼저 승인되는 Pod와 다를 수 있습니다. API 서버만 따로 실행한 실험에서 승인 건수는 5회 모두 예측과 같았지만, 3회는 승인된 순서가 달랐습니다.

예산이 회복되면 거절된 Pod의 drain도 이어질 수 있습니다. 여유 노드가 있던 v1.34.11 kind 클러스터에서는 1건이 거절된 뒤 재시도해 6.6초 만에 drain이 끝났습니다.

---

## 설치

### 실행 파일

[v0.1.0 릴리스](https://github.com/drainsim-project/kube-drainsim/releases/tag/v0.1.0)에서 플랫폼에 맞는 압축 파일을 내려받습니다.

| 운영체제 | 아키텍처 | 파일 |
| --- | --- | --- |
| Linux | amd64, arm64 | `kubectl-drainsim_linux_<arch>.tar.gz` |
| macOS | amd64, arm64 | `kubectl-drainsim_darwin_<arch>.tar.gz` |
| Windows | amd64 | `kubectl-drainsim_windows_amd64.zip` |

**Bash (Linux 또는 macOS)**

1. 운영체제와 아키텍처에 맞는 파일과 체크섬을 임시 디렉터리에 내려받습니다.

   ```bash
   cd "$(mktemp -d)"
   os="$(uname | tr '[:upper:]' '[:lower:]')"
   arch="$(uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')"
   file="kubectl-drainsim_${os}_${arch}.tar.gz"
   url="https://github.com/drainsim-project/kube-drainsim/releases/download/v0.1.0"
   curl -fLO "$url/$file"
   curl -fLO "$url/checksums.txt"
   ```

2. 체크섬을 확인합니다. `OK`가 나오지 않으면 설치하지 않습니다.

   Linux:

   ```bash
   grep " $file\$" checksums.txt | sha256sum -c -
   ```

   macOS:

   ```bash
   grep " $file\$" checksums.txt | shasum -a 256 -c -
   ```

3. 실행 파일을 꺼내 PATH에 등록합니다.

   ```bash
   tar -xzf "$file" kubectl-drainsim
   mkdir -p "$HOME/.local/bin"
   mv kubectl-drainsim "$HOME/.local/bin/"
   export PATH="$HOME/.local/bin:$PATH"
   ```

**PowerShell (Windows)**

1. 파일과 체크섬을 임시 디렉터리에 내려받습니다.

   ```powershell
   $work = Join-Path ([IO.Path]::GetTempPath()) "drainsim-v0.1.0"
   New-Item -ItemType Directory -Path $work -Force | Out-Null
   Set-Location $work
   $file = "kubectl-drainsim_windows_amd64.zip"
   $url = "https://github.com/drainsim-project/kube-drainsim/releases/download/v0.1.0"
   Invoke-WebRequest -UseBasicParsing "$url/$file" -OutFile $file
   Invoke-WebRequest -UseBasicParsing "$url/checksums.txt" -OutFile checksums.txt
   ```

2. 체크섬을 확인합니다. `True`가 나오지 않으면 설치하지 않습니다.

   ```powershell
   $expected = ((Get-Content checksums.txt | Where-Object { $_.EndsWith(" $file") }) -split " ")[0]
   (Get-FileHash $file -Algorithm SHA256).Hash -eq $expected
   ```

3. 실행 파일을 꺼내 PATH에 등록합니다.

   ```powershell
   $drainsimBin = Join-Path $env:LOCALAPPDATA "drainsim\bin"
   New-Item -ItemType Directory -Path $drainsimBin -Force | Out-Null
   Expand-Archive $file -DestinationPath extracted -Force
   Copy-Item (Join-Path extracted "kubectl-drainsim.exe") $drainsimBin -Force
   $env:PATH = "$drainsimBin;$env:PATH"
   ```

macOS 실행 파일에는 Apple Developer ID 서명이 없어 첫 실행이 제한될 수 있습니다. 이때는 아래 `go install`을 권장합니다.

### go install

Go 1.27.5 이상이 필요합니다. Go 1.21 이상은 기본 설정에서 필요한 버전을 자동으로 내려받습니다.

```sh
go install github.com/drainsim-project/kube-drainsim/cmd/kubectl-drainsim@v0.1.0
```

실행 파일은 `GOBIN`에 설치되며, 설정하지 않았다면 `go env GOPATH`가 출력하는 경로의 `bin`에 설치됩니다. 이 디렉터리가 PATH에 있어야 합니다.

### 소스 빌드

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

위에서 설정한 PATH는 현재 터미널에만 적용됩니다. 새 터미널에서도 실행하려면 해당 디렉터리를 PATH에 등록합니다. 설치한 뒤 `kubectl drainsim --help`가 실행되는지 확인합니다.

---

## 사용법

```sh
kubectl drainsim worker-1
kubectl drainsim worker-1 -o json
kubectl drainsim worker-1 --kubeconfig ./kubeconfig --context my-context
kubectl drainsim worker-1 --force
kubectl drainsim --force worker-1 --delete-emptydir-data=false -o json
kubectl drainsim worker-1 --ignore-daemonsets=false
```

한 번에 노드 하나를 분석합니다. 기본 출력은 표이며 `-o json`으로 JSON을 선택합니다. `--kubeconfig`와 `--context`는 `drainsim` 뒤에 쓰며, 노드 이름 뒤에도 둘 수 있습니다. 생략하면 기존 kubeconfig 선택 규칙(`KUBECONFIG` 또는 기본 `~/.kube/config`)과 현재 context를 사용합니다.

실제 drain에 사용할 조건에 맞춰 노드 이름 앞이나 뒤에 아래 옵션을 지정할 수 있습니다. 일부 기본값이 `kubectl drain`과 다르므로 주의합니다.

| 옵션 | drainsim 기본값 | `kubectl drain` 기본값 |
| --- | --- | --- |
| `--force` | `false` | `false` |
| `--delete-emptydir-data` | `true` | `false` |
| `--ignore-daemonsets` | `true` | `false` |

- `--force`를 켜면 컨트롤러가 없거나 소유자 DaemonSet이 삭제된 Pod도 나머지 필터와 PDB 규칙에 따라 분석합니다.
- 실제 drain에 `--delete-emptydir-data`를 붙이지 않을 때는 `kubectl drainsim worker-1 --delete-emptydir-data=false`로 분석합니다.
- 실제 drain에 `--ignore-daemonsets`를 붙이지 않을 때는 `kubectl drainsim worker-1 --ignore-daemonsets=false`로 분석합니다. 이때 소유자 DaemonSet이 존재하는 Pod는 `--force`를 켜도 `needs-flag`로 분류합니다.

분석 결과는 표준 출력에 씁니다. `blocked` 같은 판정도 정상 분석 결과이므로 조회와 출력이 완료되면 종료 코드는 0입니다. 설정, 조회 또는 출력 오류는 표준 오류에 쓰고 0이 아닌 종료 코드로 끝납니다.

---

## 조회 권한

kubeconfig의 실행 주체에는 다음 권한이 필요합니다. 권한 오류나 통신 오류가 발생하면 분석을 중단합니다.

| API 그룹 | 리소스 | 동작 | 범위 |
| --- | --- | --- | --- |
| 코어 (`""`) | `nodes` | `get` | 대상 노드, 클러스터 범위 |
| 코어 (`""`) | `pods` | `list` | 모든 네임스페이스 |
| `apps` | `daemonsets` | `get` | 대상 Pod의 소유자 DaemonSet이 있는 네임스페이스 |
| `policy` | `poddisruptionbudgets` | `list` | 대상 Pod가 있는 네임스페이스 |

이 네 가지 권한만 담은 ClusterRole을 [clusterrole.yaml](docs/examples/clusterrole.yaml)로 제공합니다. 노드에 어떤 네임스페이스의 Pod가 있을지 미리 알 수 없으므로 ClusterRoleBinding으로 연결해 모든 네임스페이스의 조회를 허용합니다. 허용한 권한은 drainsim뿐 아니라 그 계정으로 실행하는 다른 도구에도 적용됩니다.

아래 순서대로 실행합니다. 역할과 바인딩을 모든 네임스페이스에서 조회하고 만들 수 있는 관리자 계정이 필요합니다.

1. 사용할 이름이 비어 있는지 확인합니다.

   ```sh
   kubectl get clusterroles
   kubectl get clusterrolebindings,rolebindings --all-namespaces -o wide
   ```

   역할이나 ClusterRoleBinding의 이름이 `drainsim`이거나 `ROLE` 열에 `ClusterRole/drainsim`이 있으면 이미 쓰는 이름입니다. 이때는 기존 역할을 고치거나 연결하지 말고, 두 결과에 없는 새 이름을 정해 2단계에서 내려받는 파일의 `metadata.name`과 이후 명령의 역할 및 바인딩 이름에 똑같이 사용합니다. 역할 없이 바인딩만 남아 있어도 같은 이름의 역할을 만들면 그 바인딩의 계정에 바로 권한이 생깁니다.

   명령이 하나라도 실패하면 이름이 비어 있는지 알 수 없으므로 다음 단계로 넘어가지 않습니다.

2. ClusterRole 파일을 내려받아 이름과 권한을 확인합니다. Windows PowerShell에서는 `curl` 대신 `curl.exe`를 사용합니다.

   ```sh
   curl -fLO https://raw.githubusercontent.com/drainsim-project/kube-drainsim/v0.1.0/docs/examples/clusterrole.yaml
   cat clusterrole.yaml
   ```

3. ClusterRole을 만듭니다.

   ```sh
   kubectl create -f clusterrole.yaml
   ```

   `kubectl apply`는 같은 이름의 역할을 덮어쓸 수 있으므로 사용하지 않습니다. `AlreadyExists` 오류가 나면 1단계로 돌아가 다른 이름을 정합니다.

4. 실행 주체의 종류에 맞는 명령 하나만 실행해 역할을 연결합니다. `alice`, `drainsim-users`, `ops:drainsim`은 실제 사용자, 그룹, `네임스페이스:ServiceAccount`로 바꿉니다.

   사용자:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --user=alice
   ```

   그룹:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --group=drainsim-users
   ```

   ServiceAccount:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --serviceaccount=ops:drainsim
   ```

RBAC 권한은 합산되므로 관리자 역할이 있는 계정에 연결해도 기존 권한은 줄지 않습니다. 최소 권한으로 실행하려면 다른 역할이 없는 계정을 사용합니다.

권한을 회수할 때는 바인딩을 삭제합니다. 역할까지 삭제하려면 1단계의 두 번째 명령으로 그 역할을 쓰는 다른 바인딩이 없는지 먼저 확인합니다.

```sh
kubectl delete clusterrolebinding drainsim
```

---

## 검증 범위

판단 규칙은 Kubernetes v1.34의 eviction API와 `kubectl drain` 구현을 기준으로 합니다. v1.34의 공식 지원은 2026년 10월 27일에 종료됐습니다. 아래 환경에서 결과를 확인했으며, 다른 환경에서 같은 결과를 보장하지 않습니다.

| 환경 | 확인한 내용 |
| --- | --- |
| kind v0.33.0, Kubernetes v1.34.11, kubectl v1.34.11 | [공유 예산의 소진과 회복, 실제 drain과의 비교](https://github.com/drainsim-project/kube-drainsim/pull/41), 서버 dry-run의 재시도와 필요한 권한 |
| 따로 실행한 API 서버 v1.34.1, v1.35.0, v1.36.2, v1.37.0, v1.38.0과 etcd | PDB 하나를 공유하는 Pod 2개의 승인 건수. 컨트롤러와 스케줄러 없이 Pod와 PDB 상태를 직접 설정하고 버전마다 한 번씩 확인 |
| kind v0.33.0, Kubernetes v1.37.0, kubectl v1.38.0 | 아래 통합 테스트, 서버 dry-run에 필요한 권한 |

Kubernetes v1.37.0 통합 테스트는 [공유 PDB 예산 비교](docs/shared-budget.md)의 순서를 따랐고, 2026년 12월 31일에 실행했습니다.

| 단계 | 결과 |
| --- | --- |
| 1. 최초 분석(허용량 1) | drainsim은 `evictable` 1개, `no-budget` 1개로 예측. 서버 dry-run은 2건을 모두 승인했고 허용량은 1로 유지 |
| 2. 첫 번째 drain(`--timeout=30s`) | 1건 승인, 1건은 PDB 위반으로 거절돼 30초 뒤 종료 코드 1로 종료. 대체 Pod는 Pending, 허용량은 0. 승인 건수는 예측과 같았고, 승인된 Pod는 이름순 배분과 달랐음 |
| 3. 서버 dry-run(`--timeout=15s`, 허용량 0) | 5초 간격으로 재시도하다 15초 뒤 종료 코드 1로 종료. 기본 오류 출력에 PDB 이름 없음. 같은 상태에서 drainsim은 PDB 이름과 `disruptionsAllowed=0, desiredHealthy=1 < expectedPods=2`를 표시하고 바로 종료 |
| 4. 예산 회복과 두 번째 drain | 두 번째 worker의 cordon을 해제하자 대체 Pod가 Ready가 되고 허용량이 1로 회복. 남은 Pod의 판정이 `evictable`로 바뀌었고 두 번째 drain은 종료 코드 0으로 완료 |

---

## 개발 문서

- [개발 환경](docs/development.md): 저장소 준비, 필요한 도구, 로컬 검사
- [테스트 기준](docs/testing.md): 클러스터 없는 테스트와 실제 동작 검증의 구분
- [로컬 Kubernetes 검증](docs/local-cluster.md): kind에서 PDB 차단 사례 재현
- [공유 PDB 예산 비교](docs/shared-budget.md): 예산 소진과 회복을 실제 drain과 비교
- [drain 옵션별 비교](docs/drain-options.md): kind에서 세 가지 drain 옵션의 조합을 실제 drain과 비교
- [설계와 범위](docs/design.md): 해결할 문제, 판단 규칙, 결과 형식
- [협업 안내](.github/CONTRIBUTING.md): 팀의 작업 절차, 코드 리뷰, 필수 검사 기준

---

## 프로젝트 상태

중대한 버그 수정과 보안 업데이트는 가능한 범위에서 검토합니다. 현재 신규 기능 개발 계획은 없습니다(제한적 유지보수).

- 버그: [버그 제보 양식](https://github.com/drainsim-project/kube-drainsim/issues/new?template=bug_report.yml)으로 알려 주세요.
- 보안 취약점: 공개 이슈 대신 [비공개 취약점 신고](https://github.com/drainsim-project/kube-drainsim/security/advisories/new)로 알려 주세요.
- 이 저장소는 팀 프로젝트이며 외부 기여는 받지 않습니다. 팀의 작업은 [Issues](https://github.com/drainsim-project/kube-drainsim/issues)에서 관리합니다.

---

## 라이선스

[Apache License 2.0](LICENSE)
