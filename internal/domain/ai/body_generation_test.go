package ai

import (
	"strings"
	"testing"
)

func TestBodyGenerationRequestValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		req     BodyGenerationRequest
		wantErr bool
	}{
		{
			name: "vazio é válido",
			req:  BodyGenerationRequest{},
		},
		{
			name: "prompt no limite e media type válido",
			req: BodyGenerationRequest{
				Prompt:    strings.Repeat("a", MaxBodyGenerationPromptBytes),
				MediaType: "application/json",
			},
		},
		{
			name:    "prompt acima do limite",
			req:     BodyGenerationRequest{Prompt: strings.Repeat("a", MaxBodyGenerationPromptBytes+1)},
			wantErr: true,
		},
		{
			name:    "media type longo demais",
			req:     BodyGenerationRequest{MediaType: "application/" + strings.Repeat("x", maxBodyGenerationMediaTypeBytes)},
			wantErr: true,
		},
		{
			name:    "media type com quebra de linha",
			req:     BodyGenerationRequest{MediaType: "application/json\nX-Evil: 1"},
			wantErr: true,
		},
		{
			name:    "media type utf-8 inválido",
			req:     BodyGenerationRequest{MediaType: string([]byte{0xff, 0xfe})},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.req.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() err = %v, querErr = %v", err, tc.wantErr)
			}
		})
	}
}
