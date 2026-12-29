package postman

import (
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// Confere a concordância verbal singular/plural nos avisos da exportação.
func TestExportWarningsAgreement(t *testing.T) {
	doc := func(n int) portable.Collection {
		c := portable.Collection{Name: "c"}
		for range n {
			c.Environments = append(c.Environments, portable.Environment{Name: "e"})
			c.Mocks = append(c.Mocks, portable.Mock{Name: "m", Method: "GET", Path: "/x", Status: 200})
			c.Services = append(c.Services, portable.Service{Name: "s"})
			c.Flows = append(c.Flows, portable.Flow{Name: "f"})
			c.Items = append(c.Items, portable.Node{Type: portable.TypeRequest, Name: "r", Method: "POST", URL: "http://x",
				Body: &collection.Body{Mode: collection.BodyBinary, FileID: "arq"}})
		}
		return c
	}
	wrong := []string{"ambiente da coleção não cabem", "mock não existem", "fluxo não existem",
		"1 arquivo não vai no arquivo; do outro lado, escolha-os", "ambientes da coleção não cabe ", "mocks não existe ", "fluxos não existe ",
		"serviço em contêiner não existem", "serviços em contêiner não existe "}
	for _, n := range []int{1, 2} {
		_, ws, err := Export(doc(n), ExportOptions{})
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		for _, a := range ws {
			switch a.Code {
			case CodeExportEnvironments, CodeExportMocks, CodeExportServices, CodeExportFlows, CodeExportFileContent:
				seen++
			default:
				continue
			}
			for _, e := range wrong {
				if strings.Contains(a.Message, e) {
					t.Errorf("com %d: %q não concorda (%q)", n, a.Message, e)
				}
			}
		}
		if seen != 5 {
			t.Errorf("com %d: %d dos 5 avisos conferidos: %+v", n, seen, ws)
		}
	}
}
