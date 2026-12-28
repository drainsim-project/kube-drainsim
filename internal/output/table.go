// Package output은 Pod 분석 결과를 표와 JSON으로 출력합니다.
package output

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/drainsim-project/kube-drainsim/internal/analyze"
)

// Table은 verdicts를 입력 순서대로 표에 쓰고 출력 오류를 반환합니다.
// 판단 이유의 제어 문자는 표에서만 \n, \t처럼 바꿔 표시하며 verdicts는 변경하지 않습니다.
func Table(w io.Writer, verdicts []analyze.Verdict) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "NAMESPACE\tPOD\tRESULT\tREASON"); err != nil {
		return err
	}
	for _, v := range verdicts {
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", v.Namespace, v.Name, v.Result, escapeControl(v.Reason)); err != nil {
			return err
		}
	}
	return tw.Flush()
}

// escapeControl은 표의 행과 열을 깨뜨릴 수 있는 제어 문자를 Go 이스케이프 표기로 바꿉니다.
func escapeControl(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
