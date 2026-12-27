package output_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/drainsim-project/kube-drainsim/internal/analyze"
	"github.com/drainsim-project/kube-drainsim/internal/output"
)

func TestJSON(t *testing.T) {
	tests := []struct {
		name     string
		verdicts []analyze.Verdict
		want     string
	}{
		{
			name: "nil 결과를 빈 배열로 출력",
			want: `{"node":"worker-1","pods":[]}`,
		},
		{
			name:     "빈 결과를 빈 배열로 출력",
			verdicts: []analyze.Verdict{},
			want:     `{"node":"worker-1","pods":[]}`,
		},
		{
			name: "필드와 순서 및 PDB 배열을 보존",
			verdicts: []analyze.Verdict{
				{Namespace: "shop", Name: "web-b", Result: analyze.Blocked, PDBs: []string{"web", "other"}, Reason: "multiple PDBs match: web, other"},
				{Namespace: "payment", Name: "api-a", Result: analyze.Evictable, Reason: "no matching PDB"},
				{Namespace: "ops", Name: "debug", Result: analyze.NeedsFlag, PDBs: []string{}, Reason: "no controller (--force)"},
			},
			want: `{"node":"worker-1","pods":[` +
				`{"namespace":"shop","name":"web-b","result":"blocked","pdbs":["web","other"],"reason":"multiple PDBs match: web, other"},` +
				`{"namespace":"payment","name":"api-a","result":"evictable","pdbs":[],"reason":"no matching PDB"},` +
				`{"namespace":"ops","name":"debug","result":"needs-flag","pdbs":[],"reason":"no controller (--force)"}]}`,
		},
		{
			name: "판단 이유의 따옴표와 줄바꿈을 JSON에 보존",
			verdicts: []analyze.Verdict{
				{Namespace: "shop", Name: "web", Result: analyze.Undetermined, Reason: "PDB \"web\":\nnot available"},
			},
			want: `{"node":"worker-1","pods":[{"namespace":"shop","name":"web","result":"undetermined","pdbs":[],"reason":"PDB \"web\":\nnot available"}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := output.JSON(&buf, "worker-1", tt.verdicts); err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
				t.Fatalf("invalid JSON: %v: %s", err, buf.Bytes())
			}
			if err := json.Unmarshal([]byte(tt.want), &want); err != nil {
				t.Fatalf("invalid expected JSON: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("JSON() = %s, want %s", buf.Bytes(), tt.want)
			}
		})
	}
}

func TestJSONKeepsComparisonOperatorsReadable(t *testing.T) {
	verdicts := []analyze.Verdict{
		{Result: analyze.Blocked, Reason: "PDB api: disruptionsAllowed=0, desiredHealthy=1 >= expectedPods=1"},
		{Result: analyze.Undetermined, Reason: "PDB report: status.observedGeneration=2 < metadata.generation=3"},
	}
	var buf bytes.Buffer
	if err := output.JSON(&buf, "worker-1", verdicts); err != nil {
		t.Fatal(err)
	}
	for _, verdict := range verdicts {
		if !bytes.Contains(buf.Bytes(), []byte(verdict.Reason)) {
			t.Errorf("JSON output must show %q as written: %s", verdict.Reason, &buf)
		}
	}
}

func TestJSONKeepsReasonAfterTable(t *testing.T) {
	const reason = "DaemonSet shop/a\tgent\r\n not found (--force required)"
	verdicts := []analyze.Verdict{{Namespace: "shop", Name: "agent-x", Result: analyze.NeedsFlag, Reason: reason}}
	if err := output.Table(&bytes.Buffer{}, verdicts); err != nil {
		t.Fatal(err)
	}
	if verdicts[0].Reason != reason {
		t.Errorf("Table() changed the input reason to %q, want %q", verdicts[0].Reason, reason)
	}
	var buf bytes.Buffer
	if err := output.JSON(&buf, "worker-1", verdicts); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Pods []struct {
			Reason string `json:"reason"`
		} `json:"pods"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v: %s", err, &buf)
	}
	if len(got.Pods) != 1 || got.Pods[0].Reason != reason {
		t.Errorf("JSON() = %s, want one pod with reason %q", &buf, reason)
	}
}

func TestJSONWriterError(t *testing.T) {
	want := errors.New("output unavailable")
	if err := output.JSON(failingWriter{err: want}, "worker-1", nil); !errors.Is(err, want) {
		t.Errorf("JSON() error = %v, want %v", err, want)
	}
}
