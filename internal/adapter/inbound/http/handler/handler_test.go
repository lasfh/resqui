package handler

import (
	"testing"

	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestBodyLimits(t *testing.T) {
	if MaxRequestBody != 5<<20 {
		t.Errorf("MaxRequestBody = %d, quer 5 MiB", MaxRequestBody)
	}
	if MaxImportBody != 64<<20 {
		t.Errorf("MaxImportBody = %d, quer 64 MiB", MaxImportBody)
	}
	if MaxUploadBody != 33<<20 {
		t.Errorf("MaxUploadBody = %d, quer 33 MiB", MaxUploadBody)
	}
	if headroom := MaxUploadBody - shared.MaxFileBytes; headroom != 1<<20 {
		t.Errorf("folga do envelope = %d bytes, quer 1 MiB", headroom)
	}
}
