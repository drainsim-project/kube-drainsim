package output_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/drainsim-project/kube-drainsim/internal/analyze"
	"github.com/drainsim-project/kube-drainsim/internal/output"
)

func TestTable(t *testing.T) {
	tests := []struct {
		name     string
		verdicts []analyze.Verdict
		want     string
	}{
		{
			name: "빈 결과에도 머리글 출력",
			want: "NAMESPACE  POD  RESULT  REASON\n",
		},
		{
			name: "입력 순서와 판단 이유를 보존한 표",
			verdicts: []analyze.Verdict{
				{Namespace: "shop", Name: "web-b", Result: analyze.NoBudget, Reason: "budget used by web-a"},
				{Namespace: "payment", Name: "api-a", Result: analyze.Evictable, Reason: "no matching PDB"},
			},
			want: "NAMESPACE  POD    RESULT     REASON\n" +
				"shop       web-b  no-budget  budget used by web-a\n" +
				"payment    api-a  evictable  no matching PDB\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := output.Table(&buf, tt.verdicts); err != nil {
				t.Fatal(err)
			}
			if got := buf.String(); got != tt.want {
				t.Errorf("Table() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTableWriterError(t *testing.T) {
	want := errors.New("output unavailable")
	if err := output.Table(failingWriter{err: want}, nil); !errors.Is(err, want) {
		t.Errorf("Table() error = %v, want %v", err, want)
	}
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}
