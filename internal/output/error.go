package output

import (
	"errors"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// ErrorText는 err의 메시지에서 제어 문자를 이스케이프해 터미널에 표시할 문자열로 반환합니다.
// Kubernetes API 오류에는 조회한 리소스 이름이 들어갈 수 있으므로 줄바꿈과 탭도 바꿉니다.
// 로그인 플러그인의 설치 안내처럼 여러 줄로 된 다른 오류는 줄바꿈과 탭을 유지합니다.
func ErrorText(err error) string {
	var status apierrors.APIStatus
	return escapeControl(err.Error(), !errors.As(err, &status))
}
