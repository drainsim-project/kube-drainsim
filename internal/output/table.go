// Package output은 Pod 분석 결과를 표와 JSON으로 출력합니다.
package output

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/drainsim-project/kube-drainsim/internal/analyze"
)

// Table은 verdicts를 입력 순서대로 표에 쓰고 출력 오류를 반환합니다.
func Table(w io.Writer, verdicts []analyze.Verdict) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "NAMESPACE\tPOD\tRESULT\tREASON"); err != nil {
		return err
	}
	for _, v := range verdicts {
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", v.Namespace, v.Name, v.Result, v.Reason); err != nil {
			return err
		}
	}
	return tw.Flush()
}
