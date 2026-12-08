package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SecurityDo/ingext_api/model"
)

func rp(res string, privs ...string) *model.ResourcePolicy {
	return &model.ResourcePolicy{Resource: res, Privileges: privs}
}

func TestPlanRBACUpgrade(t *testing.T) {
	site := []*model.ApiPolicy{
		{Name: "data_admin", Resources: []*model.ResourcePolicy{rp("data", "*")}},
		{Name: "user", Resources: []*model.ResourcePolicy{rp("user", "read")}},
	}
	roles := []*model.Role{
		{Name: "admin", APIPolicies: []string{"user", "data_admin"}, DataPolicies: []string{"data_admin"}},
		{Name: "custom", APIPolicies: []string{"user"}},
	}
	seedP := []*model.ApiPolicy{
		{Name: "response_admin", Resources: []*model.ResourcePolicy{rp("response", "*")}},
		{Name: "user", Resources: []*model.ResourcePolicy{rp("user", "read", "update")}},
		{Name: "data_admin", Resources: []*model.ResourcePolicy{rp("data", "read")}},
	}
	seedR := []*model.Role{
		{Name: "admin", APIPolicies: []string{"user", "data_admin", "grid_admin", "response_admin"}, DataPolicies: []string{"data_admin"}},
		{Name: "analyst", APIPolicies: []string{"user"}},
	}
	p := planRBACUpgrade(site, roles, seedP, seedR, false)
	if len(p.createPolicies) != 1 || p.createPolicies[0].Name != "response_admin" || len(p.updatePolicies) != 0 {
		t.Fatalf("policies: %+v %+v", p.createPolicies, p.updatePolicies)
	}
	// admin gets response_admin only (grid_admin is nowhere: noted, skipped);
	// its existing names stay, custom is untouched, analyst is created.
	if len(p.updateRoles) != 1 || !slices.Equal(p.updateRoles[0].APIPolicies, []string{"user", "data_admin", "response_admin"}) {
		t.Fatalf("roles: %+v", p.updateRoles)
	}
	if len(p.createRoles) != 1 || p.createRoles[0].Name != "analyst" {
		t.Fatalf("create roles: %+v", p.createRoles)
	}
	notes := strings.Join(p.notes, "\n")
	if !strings.Contains(notes, "grid_admin") || !strings.Contains(notes, "api policy user differs") || strings.Contains(notes, "data_admin differs") {
		t.Errorf("notes: %s", notes)
	}
	// The site's own lists were not changed in place.
	if len(roles[0].APIPolicies) != 2 || len(site[1].Resources[0].Privileges) != 1 {
		t.Error("planning changed the site's entries")
	}
	// --update-policies: user gains update; data:* already covers read.
	p = planRBACUpgrade(site, roles, seedP, seedR, true)
	if len(p.updatePolicies) != 1 || p.updatePolicies[0].Name != "user" || !slices.Equal(p.updatePolicies[0].Resources[0].Privileges, []string{"read", "update"}) {
		t.Fatalf("update policies: %+v", p.updatePolicies)
	}
	// Second run after applying: nothing.
	site = append(site, seedP[0])
	roles[0].APIPolicies = append(roles[0].APIPolicies, "response_admin")
	roles = append(roles, seedR[1])
	if p := planRBACUpgrade(site, roles, seedP[:1], seedR[:1], false); !p.empty() {
		t.Errorf("second run: %v", p.lines())
	}
}

func TestReadSeed(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "apiPolicies.json")
	os.WriteFile(f, []byte("response_admin\n{\"name\":\"response_admin\",\"resources\":[{\"resource\":\"response\",\"privileges\":[\"*\"]}]}\n\nuser\n{\"name\":\"user\",\"resources\":[]}\n"), 0o600)
	ps, err := readSeed[model.ApiPolicy](f, func(p *model.ApiPolicy) string { return p.Name })
	if err != nil || len(ps) != 2 || ps[0].Resources[0].Resource != "response" {
		t.Fatalf("%v %+v", err, ps)
	}
	os.WriteFile(f, []byte("wrong\n{\"name\":\"user\"}\n"), 0o600)
	if _, err := readSeed[model.ApiPolicy](f, func(p *model.ApiPolicy) string { return p.Name }); err == nil {
		t.Error("mismatched key accepted")
	}
	os.WriteFile(f, []byte(`[{"name":"a","apiPolicies":["x"]}]`), 0o600)
	rs, err := readSeed[model.Role](f, func(r *model.Role) string { return r.Name })
	if err != nil || len(rs) != 1 || rs[0].APIPolicies[0] != "x" {
		t.Fatalf("array: %v %+v", err, rs)
	}
	// The real seeds parse.
	for _, d := range []string{"account_init", "grid_account_init"} {
		base := filepath.Join(os.Getenv("HOME"), "cc/docker/ingext", d, "scripts")
		if _, err := os.Stat(base); err != nil {
			continue
		}
		if _, err := readSeed[model.ApiPolicy](filepath.Join(base, "apiPolicies.json"), func(p *model.ApiPolicy) string { return p.Name }); err != nil {
			t.Errorf("%s policies: %v", d, err)
		}
		if _, err := readSeed[model.Role](filepath.Join(base, "roles.json"), func(r *model.Role) string { return r.Name }); err != nil {
			t.Errorf("%s roles: %v", d, err)
		}
	}
}
