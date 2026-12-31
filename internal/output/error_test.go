package output_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/drainsim-project/kube-drainsim/internal/output"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestErrorText(t *testing.T) {
	daemonSets := schema.GroupResource{Group: "apps", Resource: "daemonsets"}
	// 프록시 등이 일반 텍스트로 응답하면 client-go는 이 함수로 이름을 그대로 넣은 오류를 만듭니다.
	plainText := func(code int, name, body string) error {
		return apierrors.NewGenericServerResponse(code, "get", daemonSets, name, body, 0, true)
	}
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "일반 API 오류", err: apierrors.NewForbidden(daemonSets, "agent", errors.New("권한 없음")),
			want: `daemonsets.apps "agent" is forbidden: 권한 없음`},
		{name: "403의 터미널 제어 문자", err: plainText(http.StatusForbidden, "a\x1b[31mb\u009bc", "denied"),
			want: `denied (get daemonsets.apps a\x1b[31mb\u009bc)`},
		{name: "502의 줄바꿈과 탭", err: plainText(http.StatusBadGateway, "a\n\tb\r", "bad gateway"),
			want: `an error on the server ("bad gateway") has prevented the request from succeeding (get daemonsets.apps a\n\tb\r)`},
		{name: "감싼 API 오류의 글자 방향을 바꾸는 문자", err: fmt.Errorf("get DaemonSet: %w", plainText(http.StatusForbidden, "a\u202eb", "denied")),
			want: `get DaemonSet: denied (get daemonsets.apps a\u202eb)`},
		{name: "여러 줄로 된 다른 오류", err: errors.New("executable aws not found\n\n\tInstall it.\x1b[2J"),
			want: "executable aws not found\n\n\tInstall it.\\x1b[2J"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := output.ErrorText(tt.err); got != tt.want {
				t.Errorf("ErrorText() = %q, want %q", got, tt.want)
			}
		})
	}
}
