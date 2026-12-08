package api

import (
	"fmt"

	ingextAPI "github.com/SecurityDo/ingext_api/api"
	"github.com/SecurityDo/ingext_api/client"
	"github.com/SecurityDo/ingext_api/model"
	ingextModel "github.com/SecurityDo/ingext_api/model"
)

func (c *Client) AddUser(name, displayName, role, org, oauth string) error {

	// Use structured logging
	//c.Logger.Info("adding user",
	//	"name", name,
	//	"role", role,
	//)

	authService := ingextAPI.NewAuthService(c.ingextClient)

	user := &ingextModel.UserEntry{
		Username:     name,
		Email:        name,
		FirstName:    displayName,
		Roles:        []string{role},
		Organization: org,
	}

	switch oauth {
	case "Azure":
		user.OAuthProvider = "Azure AD"
		user.OAuthFlag = true
	case "Google":
		user.OAuthProvider = "Google"
		user.OAuthFlag = true
	}

	err := authService.AddUser(&ingextAPI.AddUserRequest{
		User: user,
	})
	if err != nil {
		c.Logger.Error("failed to add user", "error", err, "name", name, "role", role)
		return fmt.Errorf("failed to add user: %w", err)
	}
	return nil
}

func (c *Client) DeleteUser(username string) (err error) {

	// Use structured logging

	authService := ingextAPI.NewAuthService(c.ingextClient)

	err = authService.DeleteUser(username)
	if err != nil {
		c.Logger.Error("failed to delete user", "error", err, "name", username)
		return fmt.Errorf("failed to delete user: %w", err)
	}
	return nil
}

func (c *Client) ListUser() (users []*model.UserEntry, err error) {

	// Use structured logging

	authService := ingextAPI.NewAuthService(c.ingextClient)

	users, err = authService.ListUser()
	if err != nil {
		c.Logger.Error("failed to list user", "error", err)
		return nil, fmt.Errorf("failed to list user: %w", err)
	}
	return users, nil
}

// AddToken adds an API token on the configured site (ingextClient).
func (c *Client) AddToken(name, description, role string) (token string, err error) {
	authService := ingextAPI.NewAuthService(c.ingextClient)

	token, err = authService.AddToken(name, description, role)
	if err != nil {
		c.Logger.Error("failed to add token", "error", err, "name", name, "role", role)
		return "", fmt.Errorf("failed to add token: %w", err)
	}
	return token, nil
}

// DeleteToken removes an API token on the configured site (ingextClient).
func (c *Client) DeleteToken(name string) (err error) {
	authService := ingextAPI.NewAuthService(c.ingextClient)

	err = authService.DeleteToken(name)
	if err != nil {
		c.Logger.Error("failed to delete token", "error", err, "name", name)
		return fmt.Errorf("failed to delete token: %w", err)
	}
	return nil
}

// GPTAIAuthService builds an AuthService for the given GPT API base URL and bearer token (e.g. ingext ai --url --token).
// HTTP debug dumps are always disabled for this client. Call AddToken / DeleteToken on the returned service.
func (c *Client) GPTAIAuthService(baseURL, bearerToken string) *ingextAPI.AuthService {
	cli := client.NewIngextClient(baseURL, bearerToken, false, c.Logger)
	return ingextAPI.NewAuthService(cli)
}

func (c *Client) SetUserSitePolicy(username, policy string) error {
	authService := ingextAPI.NewAuthService(c.ingextClient)

	err := authService.SetUserSitePolicy(username, policy)
	if err != nil {
		c.Logger.Error("failed to set user site policy", "error", err, "username", username, "policy", policy)
		return fmt.Errorf("failed to set user site policy: %w", err)
	}
	return nil
}

func (c *Client) ListSitePolicy() ([]*model.SitePolicy, error) {
	authService := ingextAPI.NewAuthService(c.ingextClient)
	policies, err := authService.ListSitePolicy()
	if err != nil {
		c.Logger.Error("failed to list site policies", "error", err)
		return nil, fmt.Errorf("failed to list site policies: %w", err)
	}
	return policies, nil
}

func (c *Client) AddSitePolicy(entry *model.SitePolicy) error {
	authService := ingextAPI.NewAuthService(c.ingextClient)
	if err := authService.AddSitePolicy(entry); err != nil {
		c.Logger.Error("failed to add site policy", "error", err, "policy", entry.Name)
		return fmt.Errorf("failed to add site policy: %w", err)
	}
	return nil
}

func (c *Client) UpdateSitePolicy(entry *model.SitePolicy) error {
	authService := ingextAPI.NewAuthService(c.ingextClient)
	if err := authService.UpdateSitePolicy(entry); err != nil {
		c.Logger.Error("failed to update site policy", "error", err, "policy", entry.Name)
		return fmt.Errorf("failed to update site policy: %w", err)
	}
	return nil
}

func (c *Client) DeleteSitePolicy(name string) error {
	authService := ingextAPI.NewAuthService(c.ingextClient)
	if err := authService.DeleteSitePolicy(name); err != nil {
		c.Logger.Error("failed to delete site policy", "error", err, "policy", name)
		return fmt.Errorf("failed to delete site policy: %w", err)
	}
	return nil
}

func (c *Client) ListToken() (tokens []*model.ApiTokenEntry, err error) {

	// Use structured logging

	authService := ingextAPI.NewAuthService(c.ingextClient)

	tokens, err = authService.ListToken()
	if err != nil {
		c.Logger.Error("failed to list token", "error", err)
		return nil, fmt.Errorf("failed to list token: %w", err)
	}
	return tokens, nil
}

// RBAC roles and API policies (ingext auth upgrade-rbac).

func (c *Client) ListRole() ([]*model.Role, error) {
	roles, err := ingextAPI.NewAuthService(c.ingextClient).ListRole()
	if err != nil {
		return nil, fmt.Errorf("failed to list roles: %w", err)
	}
	return roles, nil
}

func (c *Client) AddRole(entry *model.Role) error {
	if err := ingextAPI.NewAuthService(c.ingextClient).AddRole(entry); err != nil {
		return fmt.Errorf("failed to add role %s: %w", entry.Name, err)
	}
	return nil
}

func (c *Client) UpdateRole(entry *model.Role) error {
	if err := ingextAPI.NewAuthService(c.ingextClient).UpdateRole(entry); err != nil {
		return fmt.Errorf("failed to update role %s: %w", entry.Name, err)
	}
	return nil
}

func (c *Client) ListApiPolicy() ([]*model.ApiPolicy, error) {
	policies, err := ingextAPI.NewAuthService(c.ingextClient).ListApiPolicy()
	if err != nil {
		return nil, fmt.Errorf("failed to list api policies: %w", err)
	}
	return policies, nil
}

func (c *Client) AddApiPolicy(entry *model.ApiPolicy) error {
	if err := ingextAPI.NewAuthService(c.ingextClient).AddApiPolicy(entry); err != nil {
		return fmt.Errorf("failed to add api policy %s: %w", entry.Name, err)
	}
	return nil
}

func (c *Client) UpdateApiPolicy(entry *model.ApiPolicy) error {
	if err := ingextAPI.NewAuthService(c.ingextClient).UpdateApiPolicy(entry); err != nil {
		return fmt.Errorf("failed to update api policy %s: %w", entry.Name, err)
	}
	return nil
}
