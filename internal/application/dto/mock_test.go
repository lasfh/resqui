package dto

import (
	"encoding/json"
	"testing"

	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMockServerJSON(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want string
	}{
		{
			"a coleção que nunca ligou o mock",
			MockPayload{CollectionID: "c1", Port: 8081, Routes: []MockRoute{}, Services: []ServiceSummary{}},
			`{"enabled":false,"collectionId":"c1","port":8081,"running":false,"url":"","routes":[],"services":[]}`,
		},
		{
			"o mock no ar, com rotas e serviços",
			MockPayload{
				CollectionID: "c1", Enabled: true, Port: 9000, Seed: "{}", Running: true, URL: "http://127.0.0.1:9000",
				Routes: []MockRoute{{Method: "GET", Path: "/a", Names: []string{"a", "b"}}},
				Services: []ServiceSummary{{ID: "s1", Name: "auth", PathPrefix: "/auth",
					Status: service.ServiceStatus{ServiceID: "s1", State: service.ServiceStateSleeping}}},
			},
			`{"enabled":true,"collectionId":"c1","port":9000,"seed":"{}","running":true,"url":"http://127.0.0.1:9000","routes":[{"method":"GET","path":"/a","names":["a","b"]}],"services":[{"id":"s1","name":"auth","pathPrefix":"/auth","status":{"serviceId":"s1","state":"sleeping","since":"0001-01-01T00:00:00Z"}}]}`,
		},
		{
			"uma linha da visão geral",
			MockSummary{CollectionID: "c1", Port: 9000, CollectionName: "Loja"},
			`{"enabled":false,"collectionId":"c1","port":9000,"collectionName":"Loja","running":false,"url":""}`,
		},
		{
			"uma linha da visão geral sem o nome da coleção",
			MockSummary{CollectionID: "sumiu", Port: 9001},
			`{"enabled":false,"collectionId":"sumiu","port":9001,"collectionName":"","running":false,"url":""}`,
		},
		{
			"uma rota e um serviço com tudo vazio",
			MockPayload{Routes: []MockRoute{{Names: []string{}}}, Services: []ServiceSummary{{}}},
			`{"enabled":false,"collectionId":"","port":0,"running":false,"url":"","routes":[{"method":"","path":"","names":[]}],"services":[{"id":"","name":"","pathPrefix":"","status":{"serviceId":"","state":"","since":"0001-01-01T00:00:00Z"}}]}`,
		},
		{
			"o estado ilegível, só com o motivo",
			UnreadableMockState{Error: "ocupado"},
			`{"error":"ocupado"}`,
		},
		{
			"o estado ilegível sem nada",
			UnreadableMockState{},
			`{"error":""}`,
		},
		{
			"o estado ilegível, com o sandbox",
			UnreadableMockState{Error: "ocupado", Sandbox: "seatbelt"},
			`{"error":"ocupado","sandbox":"seatbelt"}`,
		},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}

// UnreadableMockState deve manter o mesmo campo sandbox de mock.MockState.
func TestUnreadableMockStateMatchesStateFields(t *testing.T) {
	var unreadable, state map[string]any
	if err := json.Unmarshal([]byte(toJSON(t, UnreadableMockState{Error: "x", Sandbox: "seatbelt"})), &unreadable); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(toJSON(t, mock.MockState{Sandbox: "seatbelt"})), &state); err != nil {
		t.Fatal(err)
	}
	for key := range unreadable {
		if _, ok := state[key]; !ok && key != "error" {
			t.Errorf("o estado ilegível tem %q, que o estado não tem", key)
		}
	}
	if len(unreadable) != 2 {
		t.Errorf("o estado ilegível tem %d campos, quer o erro e o sandbox: %v", len(unreadable), unreadable)
	}
}
