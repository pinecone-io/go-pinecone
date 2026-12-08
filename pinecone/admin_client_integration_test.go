//go:build integration

package pinecone

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func (ts *adminIntegrationTests) TestOrganizations() {
	var originalOrgName string
	var orgId string

	ts.T().Run("ListOrganizations", func(t *testing.T) {
		orgs, err := ts.adminClient.Organization.List(context.Background())
		require.NoError(t, err)
		require.NotNil(t, orgs, "Expected organizations to be non-nil")
		require.Greater(t, len(orgs), 0, "Expected at least one organization in list")
		originalOrgName = orgs[0].Name
		orgId = orgs[0].Id
	})

	if orgId == "" {
		return
	}

	ts.T().Run("DescribeOrganization", func(t *testing.T) {
		descOrg, err := ts.adminClient.Organization.Describe(context.Background(), orgId)
		require.NoError(t, err)
		require.NotNil(t, descOrg, "Expected organization to be non-nil")
		require.Equal(t, orgId, descOrg.Id, "Expected organization ID to match")
	})

	ts.T().Run("UpdateOrganization", func(t *testing.T) {
		newName := originalOrgName + "-updated"
		updatedOrg, err := ts.adminClient.Organization.Update(context.Background(), orgId, &UpdateOrganizationParams{
			Name: &newName,
		})
		if err == nil {
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), adminCleanupTimeout)
				defer cancel()
				if _, err := ts.adminClient.Organization.Update(ctx, orgId, &UpdateOrganizationParams{
					Name: &originalOrgName,
				}); err != nil {
					t.Errorf("cleanup: failed to restore organization %s name to %q: %v", orgId, originalOrgName, err)
				}
			})
		}
		require.NoError(t, err)
		require.NotNil(t, updatedOrg, "Expected organization to be non-nil")
		require.Equal(t, newName, updatedOrg.Name, "Expected organization name to match")

		_, err = ts.adminClient.Organization.Update(context.Background(), orgId, &UpdateOrganizationParams{
			Name: &originalOrgName,
		})
		require.NoError(t, err)
	})

	// Service accounts are associated with a single organization, and cannot create new ones currently.
	// Skip explicitly testing DeleteOrganization for now.
}

func (ts *adminIntegrationTests) TestProjectsAndAPIKeys() {
	// Test project operations
	projectName := fmt.Sprintf("test-project-%s", uuid.New().String()[:6])
	var newProject *Project
	var err error
	ts.T().Run("CreateProject", func(t *testing.T) {
		maxPods := 8
		forceEncryptionWithCmek := true
		newProject, err = ts.adminClient.Project.Create(context.Background(), &CreateProjectParams{
			Name:                    projectName,
			MaxPods:                 &maxPods,
			ForceEncryptionWithCmek: &forceEncryptionWithCmek,
		})
		if err == nil && newProject != nil {
			registerAdminCleanup(ts.T(), "project", newProject.Id, ts.adminClient.Project.Delete)
		}
		require.NoError(t, err)
		require.NotNil(t, newProject, "Expected project to be non-nil")
		require.Equal(t, projectName, newProject.Name, "Expected project name to match")
		// The Admin API returns the project's effective max_pods allotment, which is
		// governed by the organization's pod quota and may exceed the requested value
		// (e.g. requesting 8 yields the org default of 50). Assert the returned value is
		// a valid allotment of at least what we requested rather than an exact echo.
		require.GreaterOrEqual(t, newProject.MaxPods, maxPods, "Expected max pods to be at least the requested value")
		require.Equal(t, forceEncryptionWithCmek, newProject.ForceEncryptionWithCmek, "Expected force encryption with CMEK to match")
	})

	if newProject == nil {
		return
	}

	ts.T().Run("DescribeProject", func(t *testing.T) {
		descProject, err := ts.adminClient.Project.Describe(context.Background(), newProject.Id)
		require.NoError(t, err)
		require.NotNil(t, descProject, "Expected project to be non-nil")
		require.Equal(t, descProject.Id, descProject.Id, "Expected project ID to match")
	})

	ts.T().Run("UpdateProject", func(t *testing.T) {
		newName := projectName + "-updated"
		newMaxPods := 10
		updatedProject, err := ts.adminClient.Project.Update(context.Background(), newProject.Id, &UpdateProjectParams{
			Name:    &newName,
			MaxPods: &newMaxPods,
		})
		require.NoError(t, err)
		require.NotNil(t, updatedProject, "Expected project to be non-nil")
		require.Equal(t, newName, updatedProject.Name, "Expected project name to match")

		updatedProject, err = ts.adminClient.Project.Describe(context.Background(), updatedProject.Id)
		require.NoError(t, err)
		// As with create, the API reports the effective max_pods allotment (>= requested),
		// not necessarily the exact requested value.
		require.GreaterOrEqual(t, updatedProject.MaxPods, newMaxPods, "Expected max pods to be at least the requested value")
	})

	ts.T().Run("ListProjects", func(t *testing.T) {
		projects, err := ts.adminClient.Project.List(context.Background())
		require.NoError(t, err)
		require.NotNil(t, projects, "Expected projects to be non-nil")
		require.Greater(t, len(projects), 0, "Expected at least one project in list")
		found := false
		for _, project := range projects {
			if project.Id == newProject.Id {
				found = true
				break
			}
		}
		require.True(t, found, "Expected project to be in project list")
	})

	// Test API key operations using project
	apiKeyName := fmt.Sprintf("test-api-key-%s", uuid.New().String()[:6])
	var newAPIKey *APIKey

	ts.T().Run("CreateAPIKey", func(t *testing.T) {
		roles := []string{"ProjectEditor", "ProjectViewer", "ControlPlaneEditor", "ControlPlaneViewer"}
		apiKeyWithSecret, err := ts.adminClient.APIKey.Create(context.Background(), newProject.Id, &CreateAPIKeyParams{
			Name:  apiKeyName,
			Roles: &roles,
		})
		if err == nil && apiKeyWithSecret != nil {
			registerAdminCleanup(ts.T(), "API key", apiKeyWithSecret.Key.Id, ts.adminClient.APIKey.Delete)
		}
		require.NoError(t, err)
		require.NotNil(t, apiKeyWithSecret, "Expected API key to be non-nil")
		require.Equal(t, apiKeyName, apiKeyWithSecret.Key.Name, "Expected API key name to match")
		require.ElementsMatch(t, roles, apiKeyWithSecret.Key.Roles, "Expected API key roles to match")
		newAPIKey = &apiKeyWithSecret.Key
	})

	ts.T().Run("DescribeAPIKey", func(t *testing.T) {
		if newAPIKey == nil {
			t.Skip("API key was not created")
		}
		descAPIKey, err := ts.adminClient.APIKey.Describe(context.Background(), newAPIKey.Id)
		require.NoError(t, err)
		require.NotNil(t, descAPIKey, "Expected API key to be non-nil")
		require.Equal(t, newAPIKey.Id, descAPIKey.Id, "Expected API key ID to match")
	})

	ts.T().Run("ListAPIKeys", func(t *testing.T) {
		if newAPIKey == nil {
			t.Skip("API key was not created")
		}
		apiKeys, err := ts.adminClient.APIKey.List(context.Background(), newProject.Id)
		require.NoError(t, err)
		require.NotNil(t, apiKeys, "Expected API keys to be non-nil")
		require.Greater(t, len(apiKeys), 0, "Expected at least one API key in list")
		found := false
		for _, apiKey := range apiKeys {
			if apiKey.Id == newAPIKey.Id {
				found = true
				break
			}
		}
		require.True(t, found, "Expected API key to be in API key list")
	})

	ts.T().Run("UpdateAPIKey", func(t *testing.T) {
		if newAPIKey == nil {
			t.Skip("API key was not created")
		}
		newName := apiKeyName + "-updated"
		newRoles := []string{"ProjectEditor", "ProjectViewer", "ControlPlaneEditor", "ControlPlaneViewer"}
		updatedAPIKey, err := ts.adminClient.APIKey.Update(context.Background(), newAPIKey.Id, &UpdateAPIKeyParams{
			Name: &newName,
		})
		require.NoError(t, err)
		require.NotNil(t, updatedAPIKey, "Expected API key to be non-nil")
		require.Equal(t, newName, updatedAPIKey.Name, "Expected API key name to match")
		require.ElementsMatch(t, newRoles, updatedAPIKey.Roles, "Expected API key roles to match")
	})

	ts.T().Run("DeleteAPIKey", func(t *testing.T) {
		if newAPIKey == nil {
			t.Skip("API key was not created")
		}
		err := ts.adminClient.APIKey.Delete(context.Background(), newAPIKey.Id)
		require.NoError(t, err)
		_, err = ts.adminClient.APIKey.Describe(context.Background(), newAPIKey.Id)
		require.Error(t, err)
		require.Contains(t, err.Error(), "API Key")
		require.Contains(t, err.Error(), "not found")
	})

	// Clean up project
	ts.T().Run("DeleteProject", func(t *testing.T) {
		err := ts.adminClient.Project.Delete(context.Background(), newProject.Id)
		require.NoError(t, err)
		_, err = ts.adminClient.Project.Describe(context.Background(), newProject.Id)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Project")
		require.Contains(t, err.Error(), "not found")
	})
}

func (ts *adminIntegrationTests) TestServiceAccounts() {
	saName := fmt.Sprintf("test-sa-%s", uuid.New().String()[:6])
	var newSA *ServiceAccount
	var originalSecret string

	ts.T().Run("CreateServiceAccount", func(t *testing.T) {
		saWithSecret, err := ts.adminClient.ServiceAccount.Create(context.Background(), &CreateServiceAccountParams{
			Name: saName,
		})
		if err == nil && saWithSecret != nil {
			registerAdminCleanup(ts.T(), "service account", saWithSecret.ServiceAccount.Id, ts.adminClient.ServiceAccount.Delete)
		}
		require.NoError(t, err)
		require.NotNil(t, saWithSecret, "Expected service account to be non-nil")
		require.Equal(t, saName, saWithSecret.ServiceAccount.Name, "Expected service account name to match")
		require.NotEmpty(t, saWithSecret.ServiceAccount.Id, "Expected service account ID to be set")
		require.NotEmpty(t, saWithSecret.ServiceAccount.ClientId, "Expected client ID to be set")
		require.NotEmpty(t, saWithSecret.ClientSecret, "Expected client secret to be returned on creation")
		newSA = &saWithSecret.ServiceAccount
		originalSecret = saWithSecret.ClientSecret
	})

	// If creation failed there is nothing to exercise; the failed subtest already
	// marks the overall test as failed.
	if newSA == nil {
		return
	}

	ts.T().Run("DescribeServiceAccount", func(t *testing.T) {
		descSA, err := ts.adminClient.ServiceAccount.Describe(context.Background(), newSA.Id)
		require.NoError(t, err)
		require.NotNil(t, descSA, "Expected service account to be non-nil")
		require.Equal(t, newSA.Id, descSA.Id, "Expected service account ID to match")
		require.Equal(t, newSA.ClientId, descSA.ClientId, "Expected client ID to match")
	})

	ts.T().Run("ListServiceAccounts", func(t *testing.T) {
		list, err := ts.adminClient.ServiceAccount.List(context.Background(), nil)
		require.NoError(t, err)
		require.NotNil(t, list, "Expected service account list to be non-nil")
		require.NotNil(t, list.Data, "Expected service account list data to be non-nil")
		found := false
		for _, sa := range list.Data {
			if sa.Id == newSA.Id {
				found = true
				break
			}
		}
		require.True(t, found, "Expected created service account to be in list")
	})

	ts.T().Run("UpdateServiceAccount", func(t *testing.T) {
		newName := saName + "-updated"
		updatedSA, err := ts.adminClient.ServiceAccount.Update(context.Background(), newSA.Id, &UpdateServiceAccountParams{
			Name: &newName,
		})
		require.NoError(t, err)
		require.NotNil(t, updatedSA, "Expected service account to be non-nil")
		require.Equal(t, newName, updatedSA.Name, "Expected service account name to match")
	})

	ts.T().Run("RotateServiceAccountSecret", func(t *testing.T) {
		rotated, err := ts.adminClient.ServiceAccount.RotateSecret(context.Background(), newSA.Id)
		require.NoError(t, err)
		require.NotNil(t, rotated, "Expected service account to be non-nil")
		require.Equal(t, newSA.Id, rotated.ServiceAccount.Id, "Expected service account ID to match")
		require.NotEmpty(t, rotated.ClientSecret, "Expected a new client secret to be returned")
		require.NotEqual(t, originalSecret, rotated.ClientSecret, "Expected rotated secret to differ from the original")
	})

	ts.T().Run("DeleteServiceAccount", func(t *testing.T) {
		err := ts.adminClient.ServiceAccount.Delete(context.Background(), newSA.Id)
		require.NoError(t, err)
		_, err = ts.adminClient.ServiceAccount.Describe(context.Background(), newSA.Id)
		require.Error(t, err, "Expected describing a deleted service account to fail")
	})
}

func (ts *adminIntegrationTests) TestRoleBindings() {
	// A role binding needs a principal and a resource scope. Create a dedicated
	// service account to act as the principal, then grant it an organization-scoped
	// role. Both the binding and the principal are deleted when the test ends.
	saName := fmt.Sprintf("test-rb-sa-%s", uuid.New().String()[:6])
	var principal *ServiceAccount

	ts.T().Run("CreatePrincipalServiceAccount", func(t *testing.T) {
		saWithSecret, err := ts.adminClient.ServiceAccount.Create(context.Background(), &CreateServiceAccountParams{
			Name: saName,
		})
		if err == nil && saWithSecret != nil {
			registerAdminCleanup(ts.T(), "service account", saWithSecret.ServiceAccount.Id, ts.adminClient.ServiceAccount.Delete)
		}
		require.NoError(t, err)
		require.NotNil(t, saWithSecret, "Expected service account to be non-nil")
		principal = &saWithSecret.ServiceAccount
	})

	if principal == nil {
		return
	}

	var newBinding *RoleBinding

	ts.T().Run("CreateRoleBinding", func(t *testing.T) {
		binding, err := ts.adminClient.RoleBinding.Create(context.Background(), &CreateRoleBindingParams{
			PrincipalId:   principal.Id,
			PrincipalType: PrincipalTypeServiceAccount,
			ResourceType:  ResourceTypeOrganization,
			Role:          "OrgMember",
		})
		if err == nil && binding != nil {
			registerAdminCleanup(ts.T(), "role binding", binding.Id, ts.adminClient.RoleBinding.Delete)
		}
		require.NoError(t, err)
		require.NotNil(t, binding, "Expected role binding to be non-nil")
		require.NotEmpty(t, binding.Id, "Expected role binding ID to be set")
		require.Equal(t, principal.Id, binding.PrincipalId, "Expected principal ID to match")
		require.Equal(t, PrincipalTypeServiceAccount, binding.PrincipalType, "Expected principal type to match")
		require.Equal(t, "OrgMember", binding.Role, "Expected role to match")
		newBinding = binding
	})

	if newBinding == nil {
		return
	}

	ts.T().Run("DescribeRoleBinding", func(t *testing.T) {
		binding, err := ts.adminClient.RoleBinding.Describe(context.Background(), newBinding.Id)
		require.NoError(t, err)
		require.NotNil(t, binding, "Expected role binding to be non-nil")
		require.Equal(t, newBinding.Id, binding.Id, "Expected role binding ID to match")
	})

	ts.T().Run("ListRoleBindings", func(t *testing.T) {
		principalType := PrincipalTypeServiceAccount
		list, err := ts.adminClient.RoleBinding.List(context.Background(), &ListRoleBindingsParams{
			PrincipalType: &principalType,
			PrincipalId:   &principal.Id,
		})
		require.NoError(t, err)
		require.NotNil(t, list, "Expected role binding list to be non-nil")
		require.NotNil(t, list.Data, "Expected role binding list data to be non-nil")
		found := false
		for _, rb := range list.Data {
			if rb.Id == newBinding.Id {
				found = true
				break
			}
		}
		require.True(t, found, "Expected created role binding to be in filtered list")
	})

	ts.T().Run("DeleteRoleBinding", func(t *testing.T) {
		err := ts.adminClient.RoleBinding.Delete(context.Background(), newBinding.Id)
		require.NoError(t, err)
		_, err = ts.adminClient.RoleBinding.Describe(context.Background(), newBinding.Id)
		require.Error(t, err, "Expected describing a deleted role binding to fail")
	})
}

func (ts *adminIntegrationTests) TestInvites() {
	// example.com is IANA-reserved and never delivers mail, so it is safe to use for
	// an invite that is created and immediately cleaned up.
	email := fmt.Sprintf("test-invite-%s@example.com", uuid.New().String()[:6])
	var newInvite *Invite

	ts.T().Run("CreateInvite", func(t *testing.T) {
		invite, err := ts.adminClient.Invite.Create(context.Background(), &CreateInviteParams{
			Email: email,
			RoleBindings: []RoleBindingInput{
				{ResourceType: ResourceTypeOrganization, Role: "OrgMember"},
			},
		})
		if err == nil && invite != nil {
			registerAdminCleanup(ts.T(), "invite", invite.Id, ts.adminClient.Invite.Delete)
		}
		require.NoError(t, err)
		require.NotNil(t, invite, "Expected invite to be non-nil")
		require.Equal(t, email, invite.Email, "Expected invite email to match")
		require.Equal(t, InviteStatusPending, invite.Status, "Expected a new invite to be pending")
		require.NotEmpty(t, invite.Id, "Expected invite ID to be set")
		newInvite = invite
	})

	if newInvite == nil {
		return
	}

	ts.T().Run("DescribeInvite", func(t *testing.T) {
		invite, err := ts.adminClient.Invite.Describe(context.Background(), newInvite.Id)
		require.NoError(t, err)
		require.NotNil(t, invite, "Expected invite to be non-nil")
		require.Equal(t, newInvite.Id, invite.Id, "Expected invite ID to match")
		require.Equal(t, email, invite.Email, "Expected invite email to match")
	})

	ts.T().Run("ListInvites", func(t *testing.T) {
		list, err := ts.adminClient.Invite.List(context.Background(), nil)
		require.NoError(t, err)
		require.NotNil(t, list, "Expected invite list to be non-nil")
		require.NotNil(t, list.Data, "Expected invite list data to be non-nil")
		found := false
		for _, inv := range list.Data {
			if inv.Id == newInvite.Id {
				found = true
				break
			}
		}
		require.True(t, found, "Expected pending invite to be in list")
	})

	ts.T().Run("ResendInvite", func(t *testing.T) {
		invite, err := ts.adminClient.Invite.Resend(context.Background(), newInvite.Id)
		require.NoError(t, err)
		require.NotNil(t, invite, "Expected invite to be non-nil")
		require.Equal(t, newInvite.Id, invite.Id, "Expected invite ID to match")
		require.NotNil(t, invite.ExpiresAt, "Expected resent invite to carry an expiration")
	})

	ts.T().Run("DeleteInvite", func(t *testing.T) {
		err := ts.adminClient.Invite.Delete(context.Background(), newInvite.Id)
		require.NoError(t, err)
		_, err = ts.adminClient.Invite.Describe(context.Background(), newInvite.Id)
		require.Error(t, err, "Expected describing a deleted invite to fail")
	})
}

func (ts *adminIntegrationTests) TestUsers() {
	// Users represent real human members of the organization. The SDK cannot create
	// users, and deleting one would remove an actual member, so this test is limited
	// to list, describe, and email-filter coverage against existing members.
	var sampleUser *User

	ts.T().Run("ListUsers", func(t *testing.T) {
		list, err := ts.adminClient.User.List(context.Background(), nil)
		require.NoError(t, err)
		require.NotNil(t, list, "Expected user list to be non-nil")
		require.NotNil(t, list.Data, "Expected user list data to be non-nil")
		if len(list.Data) == 0 {
			// An organization with no human members (e.g. service-account-only access)
			// leaves nothing to describe or filter; list coverage still ran above.
			return
		}
		sampleUser = list.Data[0]
		require.NotEmpty(t, sampleUser.Id, "Expected user ID to be set")
		require.NotEmpty(t, sampleUser.Email, "Expected user email to be set")
	})

	if sampleUser == nil {
		return
	}

	ts.T().Run("DescribeUser", func(t *testing.T) {
		user, err := ts.adminClient.User.Describe(context.Background(), sampleUser.Id)
		require.NoError(t, err)
		require.NotNil(t, user, "Expected user to be non-nil")
		require.Equal(t, sampleUser.Id, user.Id, "Expected user ID to match")
		require.Equal(t, sampleUser.Email, user.Email, "Expected user email to match")
	})

	ts.T().Run("ListUsersByEmail", func(t *testing.T) {
		list, err := ts.adminClient.User.List(context.Background(), &ListUsersParams{
			Email: &sampleUser.Email,
		})
		require.NoError(t, err)
		require.NotNil(t, list, "Expected user list to be non-nil")
		require.NotNil(t, list.Data, "Expected user list data to be non-nil")
		found := false
		for _, u := range list.Data {
			if u.Id == sampleUser.Id {
				found = true
				break
			}
		}
		require.True(t, found, "Expected email filter to return the matching user")
	})
}

const adminCleanupTimeout = time.Minute

// registerAdminCleanup deletes a resource an admin test created once the test ends,
// whether it passed, failed, or stopped early. A 404 means a subtest already deleted it.
func registerAdminCleanup(t *testing.T, kind, id string, deleteFn func(ctx context.Context, id string) error) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), adminCleanupTimeout)
		defer cancel()
		if err := deleteFn(ctx, id); err != nil && !hasIntegrationHTTPStatus(err, http.StatusNotFound) {
			t.Errorf("cleanup: failed to delete %s %s: %v", kind, id, err)
		}
	})
}
