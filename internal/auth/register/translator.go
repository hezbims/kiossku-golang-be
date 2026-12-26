package register

import (
	"errors"
	"net/http"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/presentation"
)

func translateRegisterError(err error) presentation.TranslatedError {
	var validationErr *domain.ValidationError
	if errors.As(err, &validationErr) {
		return presentation.TranslateCodes(validationErr.Codes)
	}
	if errors.Is(err, ErrRegistrationPending) {
		return presentation.TranslateCode(domain.CodeRegistrationPending)
	}
	return presentation.TranslatedError{Status: http.StatusInternalServerError}
}
