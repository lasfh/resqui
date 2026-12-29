package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Teste de propriedade da identidade na coleção sincronizada: sequências
// aleatórias (com semente fixa) de versões Swagger 2.0 / OpenAPI 3 verificam
// equivalência com a importação comum, estabilidade de IDs (incluindo volta
// de operações removidas), exatidão do relato e preservação de exemplos.

// pathSkeletons usa {} no lugar de cada parâmetro: a chave é método + esqueleto.
var pathSkeletons = []string{
	"/pets", "/pets/{}", "/pets/{}/fotos", "/lojas", "/lojas/{}/itens/{}",
	"/saude", "/arquivos/{}.json", "/v1/usuarios/{}",
}

var (
	generatedMethods   = []string{"get", "post", "put", "delete", "patch"}
	generatedTags      = []string{"pets", "lojas", "admin", "Contas", ""}
	generatedSummaries = []string{"Listar", "Listar", "Buscar", "Criar", ""} // inclui duplicata e vazio
	paramNames         = []string{"id", "petId", "codigo", "item", "x"}
)

type generatedOp struct {
	method, tag, summary string
	withOperationID      bool
}

type generatedPath struct {
	skeleton string
	params   []string
	ops      []generatedOp
}

type generatedDoc struct {
	swagger2 bool
	tags     []string
	paths    []generatedPath
}

func (c generatedPath) concrete() string {
	out := c.skeleton
	for _, p := range c.params {
		out = strings.Replace(out, "{}", "{"+p+"}", 1)
	}
	return out
}

func (d generatedDoc) keys() map[string]bool {
	out := map[string]bool{}
	for _, c := range d.paths {
		for _, o := range c.ops {
			out[strings.ToUpper(o.method)+" "+c.skeleton] = true
		}
	}
	return out
}

func (d generatedDoc) usedTags() map[string]bool {
	out := map[string]bool{}
	for _, c := range d.paths {
		for _, o := range c.ops {
			if o.tag != "" {
				out[o.tag] = true
			}
		}
	}
	return out
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// render monta o JSON manualmente para preservar a ordem gerada (maps em Go
// serializam em ordem alfabética).
func (d generatedDoc) render() string {
	var b strings.Builder
	if d.swagger2 {
		b.WriteString(`{"swagger": "2.0", "info": {"title": "Gerada", "version": "1"}, "host": "api.exemplo.com", "basePath": "/v1", "schemes": ["https"], "produces": ["application/json"], "consumes": ["application/json"]`)
	} else {
		b.WriteString(`{"openapi": "3.0.3", "info": {"title": "Gerada", "version": "1"}, "servers": [{"url": "https://api.exemplo.com/v1"}]`)
	}
	b.WriteString(`, "tags": [`)
	for i, tag := range d.tags {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, `{"name": %s, "description": %s}`, jsonString(tag), jsonString("sobre "+tag))
	}
	b.WriteString(`], "paths": {`)
	for i, c := range d.paths {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%s: {", jsonString(c.concrete()))
		for j, o := range c.ops {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s: {", jsonString(o.method))
			if o.tag != "" {
				fmt.Fprintf(&b, `"tags": [%s], `, jsonString(o.tag))
			}
			if o.summary != "" {
				fmt.Fprintf(&b, `"summary": %s, `, jsonString(o.summary))
			}
			if o.withOperationID {
				fmt.Fprintf(&b, `"operationId": %s, `, jsonString(o.method+strings.NewReplacer("/", "_", "{}", "P", ".", "_").Replace(c.skeleton)))
			}
			var params []string
			for _, p := range c.params {
				if d.swagger2 {
					params = append(params, fmt.Sprintf(`{"name": %s, "in": "path", "required": true, "type": "string", "x-example": "7"}`, jsonString(p)))
				} else {
					params = append(params, fmt.Sprintf(`{"name": %s, "in": "path", "required": true, "schema": {"type": "string"}, "example": "7"}`, jsonString(p)))
				}
			}
			params = append(params, `{"name": "pagina", "in": "query", "required": false, `+map[bool]string{true: `"type": "integer"}`, false: `"schema": {"type": "integer"}}`}[d.swagger2])
			withBody := o.method == "post" || o.method == "put" || o.method == "patch"
			if withBody && d.swagger2 {
				params = append(params, `{"name": "corpo", "in": "body", "schema": {"type": "object", "properties": {"nome": {"type": "string", "example": "Rex"}}}}`)
			}
			fmt.Fprintf(&b, `"parameters": [%s], `, strings.Join(params, ", "))
			if withBody && !d.swagger2 {
				b.WriteString(`"requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"nome": {"type": "string", "example": "Rex"}}}}}}, `)
			}
			if d.swagger2 {
				b.WriteString(`"responses": {"200": {"description": "ok", "examples": {"application/json": {"ok": true}}}, "404": {"description": "não achou"}}`)
			} else {
				b.WriteString(`"responses": {"200": {"description": "ok", "content": {"application/json": {"example": {"ok": true}}}}, "404": {"description": "não achou"}}`)
			}
			b.WriteString("}")
		}
		b.WriteString("}")
	}
	b.WriteString("}}")
	return b.String()
}

func (d generatedDoc) clone() generatedDoc {
	out := generatedDoc{swagger2: d.swagger2, tags: slices.Clone(d.tags)}
	for _, c := range d.paths {
		out.paths = append(out.paths, generatedPath{skeleton: c.skeleton, params: slices.Clone(c.params), ops: slices.Clone(c.ops)})
	}
	return out
}

func pick[T any](r *rand.Rand, list []T) T { return list[r.IntN(len(list))] }

func paramsFor(r *rand.Rand, skeleton string) []string {
	n := strings.Count(skeleton, "{}")
	var out []string
	for len(out) < n {
		// Parâmetros do mesmo caminho não podem repetir nome.
		if p := pick(r, paramNames); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func randomOp(r *rand.Rand, method string) generatedOp {
	return generatedOp{method: method, tag: pick(r, generatedTags), summary: pick(r, generatedSummaries), withOperationID: r.IntN(2) == 0}
}

func (d *generatedDoc) addOp(r *rand.Rand) {
	for range 20 {
		skel, method := pick(r, pathSkeletons), pick(r, generatedMethods)
		if d.keys()[strings.ToUpper(method)+" "+skel] {
			continue
		}
		for i := range d.paths {
			if d.paths[i].skeleton == skel {
				ops := d.paths[i].ops
				pos := r.IntN(len(ops) + 1)
				d.paths[i].ops = slices.Insert(ops, pos, randomOp(r, method))
				return
			}
		}
		pos := r.IntN(len(d.paths) + 1)
		d.paths = slices.Insert(d.paths, pos, generatedPath{skeleton: skel, params: paramsFor(r, skel), ops: []generatedOp{randomOp(r, method)}})
		return
	}
}

// mutate aplica ao documento de uma a quatro mudanças sorteadas — a operação que
// entra ou sai, os parâmetros de um caminho renomeados, a tag ou o resumo
// trocados, os caminhos e os métodos reordenados, a troca de versão, as tags
// declaradas em outra ordem —, e não o deixa sem operação.
func (d *generatedDoc) mutate(r *rand.Rand) {
	for range 1 + r.IntN(4) {
		switch r.IntN(9) {
		case 0, 1:
			d.addOp(r)
		case 2:
			if len(d.paths) == 0 {
				continue
			}
			i := r.IntN(len(d.paths))
			c := &d.paths[i]
			j := r.IntN(len(c.ops))
			c.ops = slices.Delete(c.ops, j, j+1)
			if len(c.ops) == 0 {
				d.paths = slices.Delete(d.paths, i, i+1)
			}
		case 3: // renomear os parâmetros de um caminho
			if len(d.paths) > 0 {
				c := &d.paths[r.IntN(len(d.paths))]
				c.params = paramsFor(r, c.skeleton)
			}
		case 4: // trocar a tag (inclusive para nenhuma)
			if len(d.paths) > 0 {
				c := &d.paths[r.IntN(len(d.paths))]
				c.ops[r.IntN(len(c.ops))].tag = pick(r, generatedTags)
			}
		case 5: // trocar o resumo
			if len(d.paths) > 0 {
				c := &d.paths[r.IntN(len(d.paths))]
				o := &c.ops[r.IntN(len(c.ops))]
				o.summary, o.withOperationID = pick(r, generatedSummaries), r.IntN(2) == 0
			}
		case 6: // reordenar caminhos e métodos
			r.Shuffle(len(d.paths), func(i, j int) { d.paths[i], d.paths[j] = d.paths[j], d.paths[i] })
			for i := range d.paths {
				ops := d.paths[i].ops
				r.Shuffle(len(ops), func(a, b int) { ops[a], ops[b] = ops[b], ops[a] })
			}
		case 7: // Swagger 2.0 ⇄ OpenAPI 3
			d.swagger2 = !d.swagger2
		case 8: // tags declaradas em outra ordem, ou uma a mais ou a menos
			r.Shuffle(len(d.tags), func(i, j int) { d.tags[i], d.tags[j] = d.tags[j], d.tags[i] })
			if r.IntN(2) == 0 && len(d.tags) > 0 {
				d.tags = d.tags[:len(d.tags)-1]
			} else if tag := pick(r, generatedTags); tag != "" && !slices.Contains(d.tags, tag) {
				d.tags = append(d.tags, tag)
			}
		}
	}
	if len(d.paths) == 0 {
		d.addOp(r)
	}
}

// normalizedRequest é o conteúdo da requisição sem o que é do banco: id,
// coleção, pasta (comparada pelo nome), posição, datas, chave e ids de exemplo.
func normalizedRequest(r collection.Request, folder string) string {
	r.ID, r.CollectionID, r.FolderID, r.Position, r.SourceKey = "", "", nil, 0, ""
	r.CreatedAt, r.UpdatedAt = shared.Timestamp{}, shared.Timestamp{}
	for i := range r.Examples {
		r.Examples[i].ID = ""
	}
	b, _ := json.Marshal(struct {
		Folder string
		R      collection.Request
	}{folder, r})
	return string(b)
}

// snapshot é o que takeSnapshot lê de uma coleção: a forma da árvore (nomes, tipos
// e a ordem, sem ids) e, por requisição, o conteúdo normalizado na ordem.
type snapshot struct {
	shape    []string
	contents []string
	// Só da sincronizada: chave → id, chave → conteúdo, chave → exemplos
	// (nome|status → id), pasta → id.
	ids      map[string]string
	byKey    map[string]string
	examples map[string]map[string]string
	folders  map[string]string
	seenIDs  map[string]bool
}

// takeSnapshot percorre a coleção pela API e devolve o retrato dela. De passagem
// confere o que vale em toda coleção: as posições renumeradas na ordem, nenhum
// id repetido e nenhuma chave de operação repetida.
func (h *harness) takeSnapshot(col string) snapshot {
	h.t.Helper()
	nodes, _ := h.arvore(col)
	out := snapshot{ids: map[string]string{}, byKey: map[string]string{}, examples: map[string]map[string]string{},
		folders: map[string]string{}, seenIDs: map[string]bool{}}
	var walk func(list []*collection.TreeNode, folder string, depth int)
	walk = func(list []*collection.TreeNode, folder string, depth int) {
		for i, n := range list {
			if n.Position != i+1 {
				h.t.Errorf("%s na posição %d, quer %d (posições renumeradas na ordem do documento)", n.Name, n.Position, i+1)
			}
			if out.seenIDs[n.ID] {
				h.t.Errorf("id repetido na árvore: %s", n.ID)
			}
			out.seenIDs[n.ID] = true
			out.shape = append(out.shape, fmt.Sprintf("%s%s %s %s", strings.Repeat("  ", depth), n.Type, n.Method, n.Name))
			if n.Type == "folder" {
				out.folders[n.Name] = n.ID
				walk(n.Children, n.Name, depth+1)
				continue
			}
			r := h.requisicao(n.ID)
			content := normalizedRequest(r, folder)
			out.contents = append(out.contents, content)
			if r.SourceKey != "" {
				if _, dup := out.ids[r.SourceKey]; dup {
					h.t.Errorf("chave de operação repetida: %s", r.SourceKey)
				}
				out.ids[r.SourceKey] = r.ID
				out.byKey[r.SourceKey] = content
				ex := map[string]string{}
				for _, e := range r.Examples {
					ex[fmt.Sprintf("%s|%d", e.Name, e.Status)] = e.ID
				}
				out.examples[r.SourceKey] = ex
			}
		}
	}
	walk(nodes, "", 0)
	return out
}

func TestSyncIdentityProperty(t *testing.T) {
	seeds := 40
	steps := 12
	if comCorrida {
		seeds, steps = 10, 8
	}
	if testing.Short() {
		seeds, steps = 3, 5
	}
	// returns conta, em todas as sementes, as operações que saíram e voltaram:
	// sem nenhuma, a propriedade da volta não teria sido posta à prova.
	returns := 0
	for seed := range seeds {
		t.Run(fmt.Sprintf("semente %d", seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(uint64(seed), 0x5eed))
			h := newHarness(t)
			doc := generatedDoc{swagger2: r.IntN(2) == 0, tags: []string{"pets", "lojas"}}
			for range 5 + r.IntN(8) {
				doc.addOp(r)
			}

			var prev *snapshot
			var prevDoc generatedDoc
			// keyToID é cada chave que já passou pela coleção com o id que
			// ela teve, para sempre: nem a saída do documento o apaga.
			keyToID := map[string]string{}
			col := ""
			for step := range steps {
				if step > 0 {
					doc = doc.clone()
					doc.mutate(r)
				}
				content := doc.render()
				code, res := h.syncDoc("file:///gerada/api.json", "", "gerada/api.json", content)
				if step == 0 && (code != http.StatusCreated || !res.Created) || step > 0 && (code != http.StatusOK || res.Created) {
					t.Fatalf("passo %d: sincronizar = %d %+v\n%s", step, code, res, content)
				}
				if col == "" {
					col = res.Collection.ID
				} else if res.Collection.ID != col {
					t.Fatalf("passo %d: caiu noutra coleção", step)
				}

				// A mesma árvore e o mesmo conteúdo da importação comum.
				var imported dto.ImportResult
				if code := h.doRaw(http.MethodPost, "/api/collections/import?arquivo=api.json", []byte(content), &imported); code != http.StatusCreated {
					t.Fatalf("passo %d: importar = %d", step, code)
				}
				now := h.takeSnapshot(col)
				plain := h.takeSnapshot(imported.Collection.ID)
				if !slices.Equal(now.shape, plain.shape) {
					t.Fatalf("passo %d: a árvore difere da importada\nsincronizada:\n%s\nimportada:\n%s\ndocumento:\n%s",
						step, strings.Join(now.shape, "\n"), strings.Join(plain.shape, "\n"), content)
				}
				for i := range now.contents {
					if now.contents[i] != plain.contents[i] {
						t.Errorf("passo %d: a requisição %d difere da importada\n%s\n%s", step, i, now.contents[i], plain.contents[i])
					}
				}
				if code := h.do(http.MethodDelete, "/api/collections/"+imported.Collection.ID, nil, nil); code != http.StatusNoContent {
					t.Fatalf("apagar a importada = %d", code)
				}

				// Toda operação do documento está lá, uma vez, e nada mais.
				keys := doc.keys()
				if len(now.ids) != len(keys) || len(now.contents) != len(keys) {
					t.Errorf("passo %d: %d requisições (%d com chave), quer %d", step, len(now.contents), len(now.ids), len(keys))
				}
				for k := range keys {
					if _, ok := now.ids[k]; !ok {
						t.Errorf("passo %d: falta a operação %s", step, k)
					}
				}
				if res.Requests.Total != len(keys) || res.Folders.Total != len(doc.usedTags()) || len(now.folders) != len(doc.usedTags()) {
					t.Errorf("passo %d: totais = %+v %+v, quer %d requisições e %d pastas", step, res.Requests, res.Folders, len(keys), len(doc.usedTags()))
				}

				if prev != nil {
					added, removed, updated := 0, 0, 0
					for k, id := range now.ids {
						before, kept := prev.ids[k]
						if !kept {
							added++
							if old, seen := keyToID[k]; seen {
								returns++
								if old != id {
									t.Errorf("passo %d: %s saiu e voltou com outro id: %s → %s", step, k, old, id)
								}
							}
							continue
						}
						if before != id {
							t.Errorf("passo %d: %s trocou de id: %s → %s", step, k, before, id)
						}
						if prev.byKey[k] != now.byKey[k] {
							updated++
						}
						for ns, eid := range now.examples[k] {
							if old, had := prev.examples[k][ns]; had && old != eid {
								t.Errorf("passo %d: o exemplo %s de %s trocou de id", step, ns, k)
							}
						}
					}
					for k := range prev.ids {
						if _, kept := now.ids[k]; !kept {
							removed++
						}
					}
					want := dto.RequestCounts{Added: added, Updated: updated, Removed: removed, Total: len(keys)}
					if res.Requests != want {
						t.Errorf("passo %d: requests = %+v, quer %+v\nantes:\n%s\ndepois:\n%s", step, res.Requests, want, prevDoc.render(), content)
					}
					addedFolders, removedFolders := 0, 0
					for name, id := range now.folders {
						before, kept := prev.folders[name]
						if !kept {
							addedFolders++
						} else if before != id {
							t.Errorf("passo %d: a pasta %s trocou de id", step, name)
						}
					}
					for name := range prev.folders {
						if _, kept := now.folders[name]; !kept {
							removedFolders++
						}
					}
					if res.Folders.Added != addedFolders || res.Folders.Removed != removedFolders {
						t.Errorf("passo %d: folders = %+v, quer added %d removed %d", step, res.Folders, addedFolders, removedFolders)
					}
				}

				// O mesmo documento de novo não muda nada.
				if code, res := h.syncDoc("file:///gerada/api.json", "", "gerada/api.json", content); code != http.StatusOK || !res.Unchanged {
					t.Errorf("passo %d: repetir = %d unchanged=%v", step, code, res.Unchanged)
				}
				maps.Copy(keyToID, now.ids)
				prev, prevDoc = &now, doc
			}
		})
	}
	if !testing.Short() && returns == 0 {
		t.Error("nenhuma operação saiu e voltou: o gerador não pôs a volta à prova")
	}
	t.Logf("%d operações saíram e voltaram", returns)
}
