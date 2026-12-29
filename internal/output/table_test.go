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

func TestTableEscapesReasonControlCharacters(t *testing.T) {
	tests := []struct {
		name   string
		reason string
		want   string
	}{
		{name: "일반 문자열", reason: `PDB "web": 1 >= 1, 한글 <a&b>`, want: `PDB "web": 1 >= 1, 한글 <a&b>`},
		{name: "줄바꿈", reason: "DaemonSet shop/agent\n not found", want: `DaemonSet shop/agent\n not found`},
		{name: "탭", reason: "DaemonSet shop/a\tgent not found", want: `DaemonSet shop/a\tgent not found`},
		{name: "캐리지 리턴", reason: "DaemonSet shop/agent\r\n not found", want: `DaemonSet shop/agent\r\n not found`},
		{name: "수직 탭과 폼 피드", reason: "a\vb\fc", want: `a\vb\fc`},
		{name: "터미널 제어 문자", reason: "a\x1b[2Jb\x7fc\u0085d", want: `a\x1b[2Jb\x7fc\u0085d`},
		{name: "글자 방향을 바꾸는 문자와 줄 구분 문자", reason: "a\u202eb\u2028c", want: `a\u202eb\u2028c`},
		{name: "일반 공백과 전각 공백", reason: "a b\u3000c", want: `a b\u3000c`},
		{name: "tabwriter가 특수하게 처리하는 0xff 바이트", reason: "a\xffb\tc", want: `a�b\tc`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 다음 행의 열 위치까지 비교해 앞 행의 이유가 표 구조에 영향을 주지 않는지 확인합니다.
			verdicts := []analyze.Verdict{
				{Namespace: "shop", Name: "agent-x", Result: analyze.NeedsFlag, Reason: tt.reason},
				{Namespace: "payment", Name: "api-a", Result: analyze.Evictable, Reason: "no matching PDB"},
			}
			var buf bytes.Buffer
			if err := output.Table(&buf, verdicts); err != nil {
				t.Fatal(err)
			}
			want := "NAMESPACE  POD      RESULT      REASON\n" +
				"shop       agent-x  needs-flag  " + tt.want + "\n" +
				"payment    api-a    evictable   no matching PDB\n"
			if got := buf.String(); got != want {
				t.Errorf("Table() = %q, want %q", got, want)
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
