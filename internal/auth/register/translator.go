package register

import (
	"errors"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/presentation"
)

func translateRegisterError(err error) presentation.TranslatedError {
	var validationErr *domain.ValidationError
	if errors.As(err, &validationErr) {
		return presentation.TranslateCodes(validationErr.Codes)
	}
	if errors.Is(err, ErrRateLimited) {
		return presentation.TranslateCode(domain.CodeRateLimited)
	}
	if errors.Is(err, ErrRegistrationPending) {
		return presentation.TranslateCode(domain.CodeRegistrationPending)
	}
	return presentation.TranslateCode(domain.CodeInternalError)
}
