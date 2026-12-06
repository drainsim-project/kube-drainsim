package output

import (
	"encoding/json"
	"io"

	"github.com/drainsim-project/kube-drainsim/internal/analyze"
)

type jsonReport struct {
	Node string        `json:"node"`
	Pods []jsonVerdict `json:"pods"`
}

type jsonVerdict struct {
	Namespace string         `json:"namespace"`
	Name      string         `json:"name"`
	Result    analyze.Result `json:"result"`
	PDBs      []string       `json:"pdbs"`
	Reason    string         `json:"reason"`
}

// JSON은 노드 이름과 분석 결과를 쓰며, 빈 Pod와 PDB 목록도 JSON 배열로 출력합니다.
func JSON(w io.Writer, nodeName string, verdicts []analyze.Verdict) error {
	pods := make([]jsonVerdict, len(verdicts))
	for i, v := range verdicts {
		pdbs := v.PDBs
		if pdbs == nil {
			pdbs = []string{}
		}
		pods[i] = jsonVerdict{
			Namespace: v.Namespace,
			Name:      v.Name,
			Result:    v.Result,
			PDBs:      pdbs,
			Reason:    v.Reason,
		}
	}
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(jsonReport{Node: nodeName, Pods: pods})
}
