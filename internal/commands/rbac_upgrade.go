package commands

// ingext auth upgrade-rbac brings a running site's API policies and roles up to
// the account-init seeds (docker ingext/account_init or grid_account_init
// scripts/apiPolicies.json and roles.json). Init writes those seeds only when an
// account is created, so a policy added to them later (response_admin,
// 2026-12-07) never reaches existing accounts on its own.
//
// It only adds:
//   - a seed API policy the site lacks is created;
//   - a seed role the site lacks is created;
//   - a seed role the site has gets the seed's policy names it lacks.
//
// It never deletes a policy or role, never takes a policy off a role, and never
// touches users or tokens. A site policy whose resources differ from the seed is
// reported; --update-policies adds the seed's missing resources and privileges
// to it (still additive). Nothing is written without --apply.
//
// With --gridaccount the calls go through the provider to that tenant, so one
// provider credential can upgrade each of its tenants in turn.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/SecurityDo/ingext_api/model"
	"github.com/spf13/cobra"
)

var (
	rbacPoliciesFile   string
	rbacRolesFile      string
	rbacOnlyPolicies   []string
	rbacOnlyRoles      []string
	rbacUpdatePolicies bool
	rbacApply          bool
)

var policyListCmd = &cobra.Command{
	Use:   "list-api-policy",
	Short: "List API policies",
	RunE: func(cmd *cobra.Command, args []string) error {
		policies, err := AppAPI.ListApiPolicy()
		if err != nil {
			return err
		}
		for _, p := range policies {
			fmt.Printf("ApiPolicy: %s, Resources: %s\n", p.Name, resourcesText(p.Resources))
		}
		return nil
	},
}

var roleListCmd = &cobra.Command{
	Use:   "list-role",
	Short: "List roles",
	RunE: func(cmd *cobra.Command, args []string) error {
		roles, err := AppAPI.ListRole()
		if err != nil {
			return err
		}
		for _, r := range roles {
			fmt.Printf("Role: %s, ApiPolicies: [%s], DataPolicies: [%s]\n", r.Name,
				strings.Join(r.APIPolicies, ","), strings.Join(r.DataPolicies, ","))
		}
		return nil
	},
}

var rbacUpgradeCmd = &cobra.Command{
	Use:   "upgrade-rbac",
	Short: "Add the seed API policies and role policies a site lacks (dry run unless --apply)",
	Long: `Compare the site's API policies and roles with account-init seed files and add
what is missing: seed policies, seed roles, and seed policy names on existing roles.
Nothing is deleted or taken away; users and tokens are not touched.

Seed files are account_init's format (a name line, then that entry's JSON line) or a
JSON array. --policy / --role limit the upgrade to the named entries.

  ingext auth upgrade-rbac --site kql.dev.ingext.io \
      --policies ~/cc/docker/ingext/account_init/scripts/apiPolicies.json \
      --roles ~/cc/docker/ingext/account_init/scripts/roles.json \
      --policy response_admin --role admin            # dry run
  ... --apply                                          # write it

A tenant through its provider: add --gridaccount <account> and use the
grid_account_init seeds for a grid's own site.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if rbacPoliciesFile == "" && rbacRolesFile == "" {
			return fmt.Errorf("give --policies and/or --roles")
		}
		var seedPolicies []*model.ApiPolicy
		var seedRoles []*model.Role
		var err error
		if rbacPoliciesFile != "" {
			if seedPolicies, err = readSeed[model.ApiPolicy](rbacPoliciesFile, func(p *model.ApiPolicy) string { return p.Name }); err != nil {
				return err
			}
		}
		if rbacRolesFile != "" {
			if seedRoles, err = readSeed[model.Role](rbacRolesFile, func(r *model.Role) string { return r.Name }); err != nil {
				return err
			}
		}
		seedPolicies = only(seedPolicies, rbacOnlyPolicies, func(p *model.ApiPolicy) string { return p.Name })
		seedRoles = only(seedRoles, rbacOnlyRoles, func(r *model.Role) string { return r.Name })
		if err := missingOnly("--policy", rbacOnlyPolicies, seedPolicies, func(p *model.ApiPolicy) string { return p.Name }); err != nil {
			return err
		}
		if err := missingOnly("--role", rbacOnlyRoles, seedRoles, func(r *model.Role) string { return r.Name }); err != nil {
			return err
		}

		sitePolicies, err := AppAPI.ListApiPolicy()
		if err != nil {
			return err
		}
		siteRoles, err := AppAPI.ListRole()
		if err != nil {
			return err
		}
		plan := planRBACUpgrade(sitePolicies, siteRoles, seedPolicies, seedRoles, rbacUpdatePolicies)
		for _, l := range plan.notes {
			fmt.Println("note:", l)
		}
		if plan.empty() {
			fmt.Println("up to date: nothing to change")
			return nil
		}
		for _, l := range plan.lines() {
			fmt.Println(l)
		}
		if !rbacApply {
			fmt.Println("dry run: nothing written (add --apply)")
			return nil
		}
		// Policies first: the server refuses a role naming a policy it lacks.
		for _, p := range plan.createPolicies {
			if err := AppAPI.AddApiPolicy(p); err != nil {
				return err
			}
		}
		for _, p := range plan.updatePolicies {
			if err := AppAPI.UpdateApiPolicy(p); err != nil {
				return err
			}
		}
		for _, r := range plan.createRoles {
			if err := AppAPI.AddRole(r); err != nil {
				return err
			}
		}
		for _, r := range plan.updateRoles {
			if err := AppAPI.UpdateRole(r); err != nil {
				return err
			}
		}
		fmt.Println("applied")
		return nil
	},
}

// rbacPlan is what upgrade-rbac would write. Updates carry the whole entry
// (the server replaces what it stores).
type rbacPlan struct {
	createPolicies []*model.ApiPolicy
	updatePolicies []*model.ApiPolicy
	createRoles    []*model.Role
	updateRoles    []*model.Role
	// added names per updated role, for the report
	roleAdds map[string][]string
	notes    []string
}

func (p *rbacPlan) empty() bool {
	return len(p.createPolicies)+len(p.updatePolicies)+len(p.createRoles)+len(p.updateRoles) == 0
}

func (p *rbacPlan) lines() []string {
	var out []string
	for _, x := range p.createPolicies {
		out = append(out, fmt.Sprintf("create api policy %s: %s", x.Name, resourcesText(x.Resources)))
	}
	for _, x := range p.updatePolicies {
		out = append(out, fmt.Sprintf("update api policy %s: %s", x.Name, resourcesText(x.Resources)))
	}
	for _, x := range p.createRoles {
		out = append(out, fmt.Sprintf("create role %s: api [%s], data [%s]", x.Name, strings.Join(x.APIPolicies, ","), strings.Join(x.DataPolicies, ",")))
	}
	for _, x := range p.updateRoles {
		out = append(out, fmt.Sprintf("role %s: add %s", x.Name, strings.Join(p.roleAdds[x.Name], ", ")))
	}
	return out
}

// planRBACUpgrade works out the additions; it reads nothing and writes nothing.
func planRBACUpgrade(sitePolicies []*model.ApiPolicy, siteRoles []*model.Role, seedPolicies []*model.ApiPolicy,
	seedRoles []*model.Role, updatePolicies bool) *rbacPlan {
	plan := &rbacPlan{roleAdds: map[string][]string{}}
	havePolicy := map[string]*model.ApiPolicy{}
	for _, p := range sitePolicies {
		if p != nil {
			havePolicy[p.Name] = p
		}
	}
	for _, sp := range seedPolicies {
		cur, ok := havePolicy[sp.Name]
		if !ok {
			plan.createPolicies = append(plan.createPolicies, sp)
			havePolicy[sp.Name] = sp
			continue
		}
		merged, changed := mergeResources(cur.Resources, sp.Resources)
		if !changed {
			continue
		}
		if !updatePolicies {
			plan.notes = append(plan.notes, fmt.Sprintf("api policy %s differs from the seed (site %s, seed %s); --update-policies adds the seed's",
				sp.Name, resourcesText(cur.Resources), resourcesText(sp.Resources)))
			continue
		}
		up := *cur
		up.Resources = merged
		plan.updatePolicies = append(plan.updatePolicies, &up)
	}

	haveRole := map[string]*model.Role{}
	for _, r := range siteRoles {
		if r != nil {
			haveRole[r.Name] = r
		}
	}
	for _, sr := range seedRoles {
		apiNames := knownOnly(sr.APIPolicies, func(n string) bool { return havePolicy[n] != nil }, "role "+sr.Name+": api policy", plan)
		cur, ok := haveRole[sr.Name]
		if !ok {
			nr := *sr
			nr.APIPolicies = apiNames
			plan.createRoles = append(plan.createRoles, &nr)
			continue
		}
		var adds []string
		up := *cur
		up.APIPolicies = slices.Clone(cur.APIPolicies)
		for _, n := range apiNames {
			if !slices.Contains(up.APIPolicies, n) {
				up.APIPolicies = append(up.APIPolicies, n)
				adds = append(adds, "api policy "+n)
			}
		}
		// Data policies are added only by name the site already has: upgrade-rbac
		// does not create data policies.
		up.DataPolicies = slices.Clone(cur.DataPolicies)
		for _, n := range sr.DataPolicies {
			if !slices.Contains(up.DataPolicies, n) {
				plan.notes = append(plan.notes, fmt.Sprintf("role %s: seed data policy %s not added (upgrade-rbac does not add data policies)", sr.Name, n))
			}
		}
		if len(adds) > 0 {
			plan.updateRoles = append(plan.updateRoles, &up)
			plan.roleAdds[up.Name] = adds
		}
	}
	return plan
}

// knownOnly keeps the names the site has (or will have), noting the rest.
func knownOnly(names []string, known func(string) bool, what string, plan *rbacPlan) []string {
	var out []string
	for _, n := range names {
		if known(n) {
			out = append(out, n)
		} else {
			plan.notes = append(plan.notes, fmt.Sprintf("%s %s is not on the site and not in --policies; skipped", what, n))
		}
	}
	return out
}

// mergeResources adds the seed's resources and privileges to the site's; it
// never removes one. changed is false when the site already has them all.
func mergeResources(site, seed []*model.ResourcePolicy) ([]*model.ResourcePolicy, bool) {
	out := make([]*model.ResourcePolicy, 0, len(site))
	for _, r := range site {
		c := *r
		c.Privileges = slices.Clone(r.Privileges)
		out = append(out, &c)
	}
	changed := false
	for _, s := range seed {
		i := slices.IndexFunc(out, func(r *model.ResourcePolicy) bool { return r.Resource == s.Resource })
		if i < 0 {
			c := *s
			c.Privileges = slices.Clone(s.Privileges)
			out = append(out, &c)
			changed = true
			continue
		}
		if slices.Contains(out[i].Privileges, "*") {
			continue
		}
		for _, p := range s.Privileges {
			if !slices.Contains(out[i].Privileges, p) {
				out[i].Privileges = append(out[i].Privileges, p)
				changed = true
			}
		}
	}
	return out, changed
}

func resourcesText(rs []*model.ResourcePolicy) string {
	var parts []string
	for _, r := range rs {
		parts = append(parts, r.Resource+":"+strings.Join(r.Privileges, "|"))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// readSeed reads an account-init seed file: either a JSON array, or the
// folder_set format (a key line, then that entry's JSON on the next line). A
// key that does not match the entry's name is refused.
func readSeed[T any](path string, name func(*T) string) ([]*T, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if t := bytes.TrimSpace(b); len(t) > 0 && t[0] == '[' {
		var out []*T
		if err := json.Unmarshal(t, &out); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return out, nil
	}
	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines)%2 != 0 {
		return nil, fmt.Errorf("%s: want a key line then a JSON line per entry, got %d lines", path, len(lines))
	}
	var out []*T
	for i := 0; i < len(lines); i += 2 {
		var e T
		if err := json.Unmarshal([]byte(lines[i+1]), &e); err != nil {
			return nil, fmt.Errorf("%s: entry %s: %w", path, lines[i], err)
		}
		if n := name(&e); n != lines[i] {
			return nil, fmt.Errorf("%s: key %s holds an entry named %q", path, lines[i], n)
		}
		out = append(out, &e)
	}
	return out, nil
}

func only[T any](entries []*T, names []string, name func(*T) string) []*T {
	if len(names) == 0 {
		return entries
	}
	var out []*T
	for _, e := range entries {
		if slices.Contains(names, name(e)) {
			out = append(out, e)
		}
	}
	return out
}

func missingOnly[T any](flag string, names []string, entries []*T, name func(*T) string) error {
	for _, n := range names {
		if !slices.ContainsFunc(entries, func(e *T) bool { return name(e) == n }) {
			return fmt.Errorf("%s %s is not in the seed file", flag, n)
		}
	}
	return nil
}

func init() {
	rbacUpgradeCmd.Flags().StringVar(&rbacPoliciesFile, "policies", "", "seed API policies file (account_init scripts/apiPolicies.json)")
	rbacUpgradeCmd.Flags().StringVar(&rbacRolesFile, "roles", "", "seed roles file (account_init scripts/roles.json)")
	rbacUpgradeCmd.Flags().StringSliceVar(&rbacOnlyPolicies, "policy", nil, "only these seed API policies (repeatable)")
	rbacUpgradeCmd.Flags().StringSliceVar(&rbacOnlyRoles, "role", nil, "only these seed roles (repeatable)")
	rbacUpgradeCmd.Flags().BoolVar(&rbacUpdatePolicies, "update-policies", false, "also add the seed's missing resources/privileges to existing policies")
	rbacUpgradeCmd.Flags().BoolVar(&rbacApply, "apply", false, "write the changes (default: dry run)")
	authCmd.AddCommand(policyListCmd, roleListCmd, rbacUpgradeCmd)
}
