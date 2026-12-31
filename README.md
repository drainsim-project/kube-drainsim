# drainsim

English | [한국어](README.ko.md)

A kubectl plugin that shows which Pods on a node would be refused eviction by a PodDisruptionBudget (PDB), and why, before you drain the node. Run it as `kubectl drainsim <node>`. It only reads from the cluster: it never drains, cordons, or changes any configuration.

## Example output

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

| Result | Meaning |
| --- | --- |
| `evictable` | Eviction is allowed right now |
| `no-budget` | Eviction is refused because the PDB has no budget left at the moment |
| `blocked` | Eviction is refused because of the PDB configuration: the budget is 0 even when all `expectedPods` are healthy, or more than one PDB selects the Pod |
| `needs-flag` | Without the `kubectl drain` flag shown, drain stops before evicting any Pod |
| `skipped` | drain leaves the Pod alone |
| `undetermined` | The PDB is in an error state, or there is not enough information to decide |

- Each Pod is judged separately. If any Pod is `needs-flag`, the real drain stops before it evicts any Pod.
- `evictable` only means that no PDB blocks the Pod. It does not guarantee that the whole drain succeeds or that your service stays available.
- `no-budget` and `blocked` explain why eviction is refused right now. drainsim does not predict when the budget will recover.

The full decision rules and a JSON output example are in [Design and scope](docs/design.md) (in Korean).

---

## How it differs from a server dry run

`kubectl drain --dry-run=server` also checks PDBs. However, it does not tell you which PDB is blocking or why, and it needs more than read access.

| Case | `kubectl drain --dry-run=server` | `kubectl drainsim` |
| --- | --- | --- |
| The PDB allows 0 disruptions from the start | Retries every 5 seconds by default while it keeps getting HTTP 429. Without `--timeout` it may never finish. The default error output does not name the PDB | Shows the PDB name and the values behind the decision, without retrying |
| Permissions beyond read access | `patch` on `nodes` to cordon a node that is not cordoned yet, and `create` on `pods/eviction` to request evictions | None. Runs with the ClusterRole in [Permissions](#permissions) |

Both this table and the next one assume `--ignore-daemonsets --delete-emptydir-data --force=false`.

### Pods that share one PDB

This is what happens when two Ready Pods on the same node share one PDB with `disruptionsAllowed=1`.

| Compared | Result before the budget recovers | Disruptions still allowed |
| --- | --- | --- |
| Server dry run | 2 approved (HTTP 201) | 1 |
| drainsim | 1 `evictable`, 1 `no-budget`, with the name of the Pod that was given the budget first | 1 |
| Real drain | 1 approved (HTTP 201), 1 refused (HTTP 429) | 0 |

A server dry run evaluates each request on its own and does not save the budget it would use, so it approves both Pods. In a real drain, the first approved request uses up the budget, and the other one is refused until the budget recovers.

drainsim assigns the budget in order of Pod name, so the Pod that is actually approved first can be a different one. In an experiment that ran only the API server, the number of approvals matched the prediction in all 5 runs, but the order differed in 3 of them.

Once the budget recovers, the drain can continue with the Pod that was refused. In a v1.34.11 kind cluster with a spare node, one eviction was refused, then retried, and the drain finished in 6.6 seconds.

---

## Installation

### Prebuilt binary

Download the archive for your platform from the [v0.1.0 release](https://github.com/drainsim-project/kube-drainsim/releases/tag/v0.1.0).

| OS | Architecture | File |
| --- | --- | --- |
| Linux | amd64, arm64 | `kubectl-drainsim_linux_<arch>.tar.gz` |
| macOS | amd64, arm64 | `kubectl-drainsim_darwin_<arch>.tar.gz` |
| Windows | amd64 | `kubectl-drainsim_windows_amd64.zip` |

**Bash (Linux or macOS)**

1. Download the archive for your OS and architecture, and the checksums, to a temporary directory.

   ```bash
   cd "$(mktemp -d)"
   os="$(uname | tr '[:upper:]' '[:lower:]')"
   arch="$(uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')"
   file="kubectl-drainsim_${os}_${arch}.tar.gz"
   url="https://github.com/drainsim-project/kube-drainsim/releases/download/v0.1.0"
   curl -fLO "$url/$file"
   curl -fLO "$url/checksums.txt"
   ```

2. Verify the checksum. Do not install the file unless this prints `OK`.

   Linux:

   ```bash
   grep " $file\$" checksums.txt | sha256sum -c -
   ```

   macOS:

   ```bash
   grep " $file\$" checksums.txt | shasum -a 256 -c -
   ```

3. Extract the binary and add it to your PATH.

   ```bash
   tar -xzf "$file" kubectl-drainsim
   mkdir -p "$HOME/.local/bin"
   mv kubectl-drainsim "$HOME/.local/bin/"
   export PATH="$HOME/.local/bin:$PATH"
   ```

**PowerShell (Windows)**

1. Download the archive and the checksums to a temporary directory.

   ```powershell
   $work = Join-Path ([IO.Path]::GetTempPath()) "drainsim-v0.1.0"
   New-Item -ItemType Directory -Path $work -Force | Out-Null
   Set-Location $work
   $file = "kubectl-drainsim_windows_amd64.zip"
   $url = "https://github.com/drainsim-project/kube-drainsim/releases/download/v0.1.0"
   Invoke-WebRequest -UseBasicParsing "$url/$file" -OutFile $file
   Invoke-WebRequest -UseBasicParsing "$url/checksums.txt" -OutFile checksums.txt
   ```

2. Verify the checksum. Do not install the file unless this prints `True`.

   ```powershell
   $expected = ((Get-Content checksums.txt | Where-Object { $_.EndsWith(" $file") }) -split " ")[0]
   (Get-FileHash $file -Algorithm SHA256).Hash -eq $expected
   ```

3. Extract the binary and add it to your PATH.

   ```powershell
   $drainsimBin = Join-Path $env:LOCALAPPDATA "drainsim\bin"
   New-Item -ItemType Directory -Path $drainsimBin -Force | Out-Null
   Expand-Archive $file -DestinationPath extracted -Force
   Copy-Item (Join-Path extracted "kubectl-drainsim.exe") $drainsimBin -Force
   $env:PATH = "$drainsimBin;$env:PATH"
   ```

The macOS binaries are not signed with an Apple Developer ID, so macOS may block the first run. If that happens, use `go install` below.

### go install

Requires Go 1.27.5 or later. With default settings, Go 1.21 or later downloads the required version automatically.

```sh
go install github.com/drainsim-project/kube-drainsim/cmd/kubectl-drainsim@v0.1.0
```

The binary is installed in `GOBIN` or, if that is not set, in the `bin` directory under the path that `go env GOPATH` prints. That directory must be in your PATH.

### Build from source

You need Go and kubectl. Run the build from the repository root. For the Go version and development tools, see [Development environment](docs/development.md) (in Korean).

Bash (Linux or macOS):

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

The PATH set above applies only to the current terminal. To use the plugin in new terminals, add the directory to your PATH permanently. After installing, check that `kubectl drainsim --help` runs.

---

## Usage

```sh
kubectl drainsim worker-1
kubectl drainsim worker-1 -o json
kubectl drainsim worker-1 --kubeconfig ./kubeconfig --context my-context
kubectl drainsim worker-1 --force
kubectl drainsim --force worker-1 --delete-emptydir-data=false -o json
kubectl drainsim worker-1 --ignore-daemonsets=false
```

drainsim analyzes one node at a time. It prints a table by default, and `-o json` selects JSON. Put `--kubeconfig` and `--context` after `drainsim`; they can also follow the node name. If you omit them, drainsim uses the usual kubeconfig rules (`KUBECONFIG` or the default `~/.kube/config`) and the current context.

To match the conditions of your real drain, set the flags below before or after the node name. Note that some defaults differ from `kubectl drain`.

| Flag | drainsim default | `kubectl drain` default |
| --- | --- | --- |
| `--force` | `false` | `false` |
| `--delete-emptydir-data` | `true` | `false` |
| `--ignore-daemonsets` | `true` | `false` |

- With `--force`, Pods that have no controller, or whose owner DaemonSet was deleted, are also checked against the remaining filters and the PDB rules.
- If your real drain will not use `--delete-emptydir-data`, analyze with `kubectl drainsim worker-1 --delete-emptydir-data=false`.
- If your real drain will not use `--ignore-daemonsets`, analyze with `kubectl drainsim worker-1 --ignore-daemonsets=false`. Pods whose owner DaemonSet exists are then `needs-flag`, even with `--force`.

Results go to standard output. Decisions such as `blocked` are normal results, so the exit code is 0 once the cluster has been read and the output has been written. Configuration, read, and output errors go to standard error with a nonzero exit code.

---

## Permissions

The identity in your kubeconfig needs the permissions below. drainsim stops the analysis if it gets a permission or connection error.

| API group | Resource | Verb | Scope |
| --- | --- | --- | --- |
| core (`""`) | `nodes` | `get` | The target node, cluster-scoped |
| core (`""`) | `pods` | `list` | All namespaces |
| `apps` | `daemonsets` | `get` | Namespaces that contain the owner DaemonSets of the target Pods |
| `policy` | `poddisruptionbudgets` | `list` | Namespaces that contain the target Pods |

[clusterrole.yaml](docs/examples/clusterrole.yaml) defines a ClusterRole with only these four permissions. You cannot know in advance which namespaces the Pods on a node belong to, so bind the role with a ClusterRoleBinding to allow reads in all namespaces. The permissions apply to every tool that runs as that account, not only to drainsim.

Follow the steps below in order. You need an administrator account that can list and create roles and bindings in all namespaces.

1. Check that the name you want is free.

   ```sh
   kubectl get clusterroles
   kubectl get clusterrolebindings,rolebindings --all-namespaces -o wide
   ```

   The name is taken if a role or ClusterRoleBinding is named `drainsim`, or if the `ROLE` column shows `ClusterRole/drainsim`. In that case, do not edit or bind the existing role. Choose a new name that appears in neither result, and use it for `metadata.name` in the file you download in step 2 and for the role and binding names in the later commands. Even if only a binding is left without its role, creating a role with that name immediately grants the permissions to the accounts in the binding.

   If either command fails, you cannot tell whether the name is free, so do not continue.

2. Download the ClusterRole file, then check its name and permissions. In Windows PowerShell, use `curl.exe` instead of `curl`.

   ```sh
   curl -fLO https://raw.githubusercontent.com/drainsim-project/kube-drainsim/v0.1.0/docs/examples/clusterrole.yaml
   cat clusterrole.yaml
   ```

3. Create the ClusterRole.

   ```sh
   kubectl create -f clusterrole.yaml
   ```

   Do not use `kubectl apply`, because it can overwrite an existing role with the same name. If you get an `AlreadyExists` error, go back to step 1 and choose another name.

4. Bind the role by running only the one command that matches your kind of account. Replace `alice`, `drainsim-users`, or `ops:drainsim` with your actual user, group, or `namespace:ServiceAccount`.

   User:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --user=alice
   ```

   Group:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --group=drainsim-users
   ```

   ServiceAccount:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --serviceaccount=ops:drainsim
   ```

RBAC permissions add up, so binding this role to an account that already has an administrator role does not reduce its permissions. To run with the least privilege, use an account that has no other roles.

To revoke the permissions, delete the binding. Before you delete the role as well, use the second command in step 1 to check that no other binding uses it.

```sh
kubectl delete clusterrolebinding drainsim
```

---

## Tested environments

The decision rules follow the eviction API and the `kubectl drain` implementation in Kubernetes v1.34, whose official support ended on October 27, 2026. The results were checked in the environments below. The same results are not guaranteed in other environments.

| Environment | What was checked |
| --- | --- |
| kind v0.33.0, Kubernetes v1.34.11, kubectl v1.34.11 | [Using up and recovering a shared budget, compared with a real drain](https://github.com/drainsim-project/kube-drainsim/pull/41) (in Korean), and the retries and permissions of a server dry run |
| Standalone API servers v1.34.1, v1.35.0, v1.36.2, v1.37.0, and v1.38.0 with etcd | The number of approvals for two Pods that share one PDB. Pod and PDB status were set directly, without controllers or a scheduler, once per version |
| kind v0.33.0, Kubernetes v1.37.0, kubectl v1.38.0 | The integration test below, and the permissions that a server dry run needs |

The Kubernetes v1.37.0 integration test followed the steps in [Shared PDB budget comparison](docs/shared-budget.md) (in Korean) and was run on December 31, 2026.

| Step | Result |
| --- | --- |
| 1. First analysis (1 disruption allowed) | drainsim predicted 1 `evictable` and 1 `no-budget`. The server dry run approved both, and the PDB still allowed 1 disruption |
| 2. First drain (`--timeout=30s`) | 1 approved. The other was refused for violating the PDB, and the drain ended after 30 seconds with exit code 1. The replacement Pod was Pending and the PDB allowed 0 disruptions. The number of approvals matched the prediction, but the approved Pod was not the first one by name |
| 3. Server dry run (`--timeout=15s`, 0 disruptions allowed) | Retried every 5 seconds and ended after 15 seconds with exit code 1. The default error output did not name the PDB. In the same state, drainsim showed the PDB name and `disruptionsAllowed=0, desiredHealthy=1 < expectedPods=2`, and exited immediately |
| 4. Budget recovery and second drain | After the second worker was uncordoned, the replacement Pod became Ready and the PDB allowed 1 disruption again. The remaining Pod changed to `evictable`, and the second drain completed with exit code 0 |

---

## Developer documentation

These documents are written in Korean.

- [Development environment](docs/development.md): repository setup, required tools, local checks
- [Testing guidelines](docs/testing.md): tests without a cluster, and verification of real behavior
- [Local Kubernetes verification](docs/local-cluster.md): reproducing a drain blocked by a PDB in kind
- [Shared PDB budget comparison](docs/shared-budget.md): using up and recovering a budget, compared with a real drain
- [Drain flag comparison](docs/drain-options.md): combinations of the three drain flags, compared with a real drain in kind
- [Design and scope](docs/design.md): the problem, decision rules, and output format
- [Team workflow](.github/CONTRIBUTING.md): how the team works, code review, and required checks

---

## Project status

Critical bug fixes and security updates will be considered on a best-effort basis. No new features are currently planned (maintenance mode).

- Bugs: use the [bug report form](https://github.com/drainsim-project/kube-drainsim/issues/new?template=bug_report.yml). The form is in Korean, but you can write in English.
- Security vulnerabilities: use [private vulnerability reporting](https://github.com/drainsim-project/kube-drainsim/security/advisories/new) instead of a public issue.
- This is a team project and does not accept external contributions. The team tracks its work in [Issues](https://github.com/drainsim-project/kube-drainsim/issues).

---

## License

[Apache License 2.0](LICENSE)
