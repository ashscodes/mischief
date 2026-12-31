package mischief

import "testing"

func TestInvalidSetup(t *testing.T) {
	srv := NewServer(t)
	srv.Get("/users").FailFirst(0, 503).ThenStatus(200)

	key := routeKey{"GET", "/users"}
	r := &Route{}
	for name, err := range map[string]error{
		"bad method":         validateKey("GET NOW", "/"),
		"query":              validateKey("GET", "/users?q=1"),
		"negative count":     r.checkFailure(-1, 503),
		"low status":         r.checkFailure(0, 399),
		"high status":        r.checkFailure(1, 600),
		"duplicate modifier": (&Route{failFirstSet: true}).checkFailure(0, 503),
		"informational":      r.checkFinal(199, false),
		"no content":         r.checkFinal(204, true),
		"finished":           (&Route{finished: true}).checkFinal(200, false),
		"duplicate route":    srv.register(key, scenario{}),
		"empty method":       validateKey("", "/"),
		"relative path":      validateKey("GET", "users"),
		"fragment":           validateKey("GET", "/users#name"),
		"terminal 600":       r.checkFinal(600, false),
		"HEAD JSON":          (&Route{key: routeKey{method: "HEAD"}}).checkFinal(200, true),
		"205 JSON":           r.checkFinal(205, true),
		"304 JSON":           r.checkFinal(304, true),
	} {
		if err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}

	err := r.checkFailure(0, 400)
	if err != nil {
		t.Fatal(err)
	}

	err = r.checkFinal(599, false)
	if err != nil {
		t.Fatal(err)
	}
}
