package pinecone

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/pinecone-io/go-pinecone/v8/internal/gen"
	"github.com/pinecone-io/go-pinecone/v8/internal/gen/admin"
	"github.com/pinecone-io/go-pinecone/v8/internal/provider"
	"github.com/pinecone-io/go-pinecone/v8/internal/useragent"
)

// AdminClient provides access to Pinecone's administrative APIs, which supports
// managing projects, organizations, API keys, role bindings, service accounts,
// invites, and users. It is constructed using [NewAdminClient] or
// [NewAdminClientWithContext].
type AdminClient struct {
	// Project provides methods for creating, updating, listing, describing,
	// and deleting projects.
	Project ProjectClient

	// Organization provides methods for listing, describing, updating,
	// and deleting organizations.
	Organization OrganizationClient

	// APIKey provides methods for creating, updating, listing, describing,
	// and deleting API keys within a project.
	APIKey APIKeyClient

	// RoleBinding provides methods for creating, listing, describing, and
	// deleting role bindings, which grant roles to principals (users, service
	// accounts, API keys, and invites) at an organization or project scope.
	RoleBinding RoleBindingClient

	// ServiceAccount provides methods for creating, updating, listing, describing,
	// deleting, and rotating the secret of service accounts within an organization.
	ServiceAccount ServiceAccountClient

	// Invite provides methods for creating, listing, describing, resending, and
	// deleting invitations to join the organization.
	Invite InviteClient

	// User provides methods for listing, describing, and deleting users within
	// the organization.
	User UserClient
}

// ProjectClient provides an interface for managing Pinecone projects.
type ProjectClient interface {
	// Create a new project.
	Create(ctx context.Context, in *CreateProjectParams) (*Project, error)

	// Update an existing project by ID.
	Update(ctx context.Context, projectId string, in *UpdateProjectParams) (*Project, error)

	// List all projects available to the authenticated service account.
	List(ctx context.Context) ([]*Project, error)

	// Describe an existing project by ID.
	Describe(ctx context.Context, projectId string) (*Project, error)

	// Delete a project by ID. The project's indexes, collections, backups, and assistants must be
	// deleted first.
	Delete(ctx context.Context, projectId string) error
}

// OrganizationClient provides an interface for managing organizations.
type OrganizationClient interface {
	// List all organizations available to the authenticated service account.
	List(ctx context.Context) ([]*Organization, error)

	// Describe an organization by ID.
	Describe(ctx context.Context, organizationId string) (*Organization, error)

	// Update an existing organization by ID.
	Update(ctx context.Context, organizationId string, in *UpdateOrganizationParams) (*Organization, error)

	// Delete an organization by ID. The organization must be on the Free plan, have an active payment
	// status, and have no projects.
	Delete(ctx context.Context, organizationId string) error
}

// APIKeyClient provides an interface for managing API keys within a project.
type APIKeyClient interface {
	// Create a new API key. The returned [APIKeyWithSecret] contains the secret, which is returned
	// only once.
	Create(ctx context.Context, projectId string, in *CreateAPIKeyParams) (*APIKeyWithSecret, error)

	// Update an existing API key by ID.
	Update(ctx context.Context, apiKeyId string, in *UpdateAPIKeyParams) (*APIKey, error)

	// List all API keys within a project by project ID.
	List(ctx context.Context, projectId string) ([]*APIKey, error)

	// Describe an API key by ID.
	Describe(ctx context.Context, apiKeyId string) (*APIKey, error)

	// Delete an API key by ID.
	Delete(ctx context.Context, apiKeyId string) error
}

// RoleBindingClient provides an interface for managing role bindings, which grant
// roles to principals (users, service accounts, API keys, and invites) at an
// organization or project scope.
type RoleBindingClient interface {
	// Create a new role binding.
	Create(ctx context.Context, in *CreateRoleBindingParams) (*RoleBinding, error)

	// List role bindings, optionally filtered by principal, resource, or role.
	List(ctx context.Context, in *ListRoleBindingsParams) (*RoleBindingList, error)

	// Describe a role binding by ID.
	Describe(ctx context.Context, roleBindingId string) (*RoleBinding, error)

	// Delete a role binding by ID.
	Delete(ctx context.Context, roleBindingId string) error
}

// ServiceAccountClient provides an interface for managing service accounts within
// an organization.
type ServiceAccountClient interface {
	// Create a new service account. The returned [ServiceAccountWithSecret] contains
	// the OAuth client secret, which is returned only once.
	Create(ctx context.Context, in *CreateServiceAccountParams) (*ServiceAccountWithSecret, error)

	// Update an existing service account by ID.
	Update(ctx context.Context, serviceAccountId string, in *UpdateServiceAccountParams) (*ServiceAccount, error)

	// List all service accounts within the organization.
	List(ctx context.Context, in *ListServiceAccountsParams) (*ServiceAccountList, error)

	// Describe a service account by ID.
	Describe(ctx context.Context, serviceAccountId string) (*ServiceAccount, error)

	// Rotate the OAuth client secret for a service account by ID. The returned
	// [ServiceAccountWithSecret] contains the new secret, which is returned only
	// once; the previous secret is invalidated.
	RotateSecret(ctx context.Context, serviceAccountId string) (*ServiceAccountWithSecret, error)

	// Delete a service account by ID.
	Delete(ctx context.Context, serviceAccountId string) error
}

// InviteClient provides an interface for managing invitations to join the organization.
type InviteClient interface {
	// Create and send a new invite. The role bindings must include at least one
	// organization-scoped binding that grants organization membership.
	Create(ctx context.Context, in *CreateInviteParams) (*Invite, error)

	// List invites in the organization.
	List(ctx context.Context, in *ListInvitesParams) (*InviteList, error)

	// Describe an invite by ID.
	Describe(ctx context.Context, inviteId string) (*Invite, error)

	// Resend an existing invite by ID, extending its expiration.
	Resend(ctx context.Context, inviteId string) (*Invite, error)

	// Delete an invite by ID.
	Delete(ctx context.Context, inviteId string) error
}

// UserClient provides an interface for managing users within the organization.
type UserClient interface {
	// List users in the organization, optionally filtered by email.
	List(ctx context.Context, in *ListUsersParams) (*UserList, error)

	// Describe a user by ID.
	Describe(ctx context.Context, userId string) (*User, error)

	// Delete a user by ID, removing them from the organization.
	Delete(ctx context.Context, userId string) error
}

// DefaultProjectClient is the default implementation of [ProjectClient].
type DefaultProjectClient struct {
	restClient *admin.Client
}

// DefaultOrganizationClient is the default implementation of [OrganizationClient].
type DefaultOrganizationClient struct {
	restClient *admin.Client
}

// DefaultApiKeyClient is the default implementation of [APIKeyClient].
type DefaultApiKeyClient struct {
	restClient *admin.Client
}

// DefaultRoleBindingClient is the default implementation of [RoleBindingClient].
type DefaultRoleBindingClient struct {
	restClient *admin.Client
}

// DefaultServiceAccountClient is the default implementation of [ServiceAccountClient].
type DefaultServiceAccountClient struct {
	restClient *admin.Client
}

// DefaultInviteClient is the default implementation of [InviteClient].
type DefaultInviteClient struct {
	restClient *admin.Client
}

// DefaultUserClient is the default implementation of [UserClient].
type DefaultUserClient struct {
	restClient *admin.Client
}

// NewAdminClientParams contains parameters used to configure the [AdminClient].
// You must provide either a client ID and secret, or an access token, either directly or via environment
// variables (PINECONE_CLIENT_ID, PINECONE_CLIENT_SECRET, PINECONE_ACCESS_TOKEN). If both are available,
// the access token takes precedence.
type NewAdminClientParams struct {
	// (Optional) The OAuth client ID of a service account. Falls back to PINECONE_CLIENT_ID.
	// Ignored when an access token is provided.
	ClientId string

	// (Optional) The OAuth client secret of a service account. Falls back to PINECONE_CLIENT_SECRET.
	// Ignored when an access token is provided.
	ClientSecret string

	// (Optional) An OAuth access token sent as-is as the Bearer token. Falls back to
	// PINECONE_ACCESS_TOKEN. Takes precedence over ClientId and ClientSecret. It is never refreshed.
	AccessToken string

	// (Optional) The host URL of the Pinecone Admin API. Falls back to PINECONE_CONTROLLER_HOST, then
	// "https://api.pinecone.io". "https://" is prepended if no scheme is given, as in
	// "localhost:8443". Does not affect the OAuth token endpoint.
	Host string

	// (Optional) Additional headers to include in every Admin API request. Merged over headers parsed
	// from the PINECONE_ADDITIONAL_HEADERS environment variable (a JSON object); values here take
	// precedence. Not sent on the OAuth token request.
	Headers *map[string]string

	// (Optional) The HTTP client used for Admin API requests and the OAuth token request.
	RestClient *http.Client

	// (Optional) A source tag appended to the User-Agent header for request attribution.
	SourceTag *string
}

// NewAdminClient returns a new [AdminClient] using the given parameters and context.Background.
//
// Credentials are resolved in this order:
//   - If AccessToken (or PINECONE_ACCESS_TOKEN) is set, it is sent as the Bearer token as-is. ClientId
//     and ClientSecret are ignored, even if passed explicitly, and no token exchange is performed. This
//     token is never refreshed; once it expires, requests fail with an authentication error.
//   - Otherwise ClientId and ClientSecret (or PINECONE_CLIENT_ID and PINECONE_CLIENT_SECRET) are
//     exchanged for an access token using the OAuth client credentials flow. The client refreshes this
//     token before it expires and, if a request is rejected with 401 Unauthorized, obtains a new token
//     and retries the request once.
func NewAdminClient(in NewAdminClientParams) (*AdminClient, error) {
	return NewAdminClientWithContext(context.Background(), in)
}

// NewAdminClientWithContext returns a new [AdminClient] using the provided context and parameters.
// The context bounds the initial OAuth token request only.
//
// Credentials are resolved in this order:
//   - If AccessToken (or PINECONE_ACCESS_TOKEN) is set, it is sent as the Bearer token as-is. ClientId
//     and ClientSecret are ignored, even if passed explicitly, and no token exchange is performed. This
//     token is never refreshed; once it expires, requests fail with an authentication error.
//   - Otherwise ClientId and ClientSecret (or PINECONE_CLIENT_ID and PINECONE_CLIENT_SECRET) are
//     exchanged for an access token using the OAuth client credentials flow. The client refreshes this
//     token before it expires and, if a request is rejected with 401 Unauthorized, obtains a new token
//     and retries the request once.
func NewAdminClientWithContext(ctx context.Context, in NewAdminClientParams) (*AdminClient, error) {
	clientOptions := buildAdminClientOptions(in)
	var authOptions []admin.ClientOption

	accessToken := valueOrFallback(in.AccessToken, os.Getenv("PINECONE_ACCESS_TOKEN"))
	if accessToken != "" {
		// A caller-supplied token can't be re-minted, so it is sent as-is.
		authProvider := provider.NewHeaderProvider("Authorization", fmt.Sprintf("Bearer %s", accessToken))
		authOptions = append(authOptions, admin.WithRequestEditorFn(authProvider.Intercept))
	} else {
		// Fall back to client ID and secret if access token is not provided
		clientId := valueOrFallback(in.ClientId, os.Getenv("PINECONE_CLIENT_ID"))
		clientSecret := valueOrFallback(in.ClientSecret, os.Getenv("PINECONE_CLIENT_SECRET"))
		if clientId == "" {
			return nil, fmt.Errorf("no ClientId provided, please pass an ClientId for authorization through NewAdminClientParams or set the PINECONE_CLIENT_ID environment variable")
		}
		if clientSecret == "" {
			return nil, fmt.Errorf("no ClientSecret provided, please pass an ClientSecret for authorization through NewAdminClientParams or set the PINECONE_CLIENT_SECRET environment variable")
		}

		tokenOptions := buildAdminTokenOptions(in)
		initial, err := getAuthTokenFunc(ctx, clientId, clientSecret, tokenOptions...)
		if err != nil {
			return nil, err
		}
		tokens := newRefreshingTokenSource(initial, func(ctx context.Context) (*authTokenResponse, error) {
			return getAuthTokenFunc(ctx, clientId, clientSecret, tokenOptions...)
		})

		var base admin.HttpRequestDoer = http.DefaultClient
		if in.RestClient != nil {
			base = in.RestClient
		}
		authOptions = append(authOptions,
			admin.WithRequestEditorFn(tokens.Intercept),
			admin.WithHTTPClient(&tokenRefreshingDoer{base: base, tokens: tokens}),
		)
	}

	hostOverride := valueOrFallback(in.Host, os.Getenv("PINECONE_CONTROLLER_HOST"))
	if hostOverride != "" {
		var err error
		hostOverride, err = ensureURLScheme(hostOverride)
		if err != nil {
			return nil, err
		}
	}

	clientOptions = append(clientOptions, authOptions...)
	adminClient, err := newAdminClient(valueOrFallback(hostOverride, "https://api.pinecone.io"), clientOptions...)
	if err != nil {
		return nil, err
	}

	return &AdminClient{
		Project: &DefaultProjectClient{
			restClient: adminClient,
		},
		Organization: &DefaultOrganizationClient{
			restClient: adminClient,
		},
		APIKey: &DefaultApiKeyClient{
			restClient: adminClient,
		},
		RoleBinding: &DefaultRoleBindingClient{
			restClient: adminClient,
		},
		ServiceAccount: &DefaultServiceAccountClient{
			restClient: adminClient,
		},
		Invite: &DefaultInviteClient{
			restClient: adminClient,
		},
		User: &DefaultUserClient{
			restClient: adminClient,
		},
	}, nil
}

// testing abstractions
var (
	getAuthTokenFunc = getAuthToken
	newAdminClient   = admin.NewClient
)

// CreateProjectParams contains parameters for creating a new project.
type CreateProjectParams struct {
	// The name of the new project.
	Name string `json:"name"`

	// (Optional) Whether to force encryption with a customer-managed encryption key (CMEK). Default is `false`.
	// Once enabled, CMEK encryption cannot be disabled.
	ForceEncryptionWithCmek *bool `json:"force_encryption_with_cmek,omitempty"`

	// (Optional) The maximum number of Pods that can be created in the project. Default is `0` (serverless only).
	MaxPods *int `json:"max_pods,omitempty"`
}

// Create creates a new project.
//
// Parameters:
//   - ctx: The request context.
//   - in: A pointer to [CreateProjectParams] containing the new project's configuration.
//
// Returns a pointer to a [Project] or an error.
//
// Example:
//
//	ctx := context.Background()
//	project, err := adminClient.Project.Create(ctx, &pinecone.CreateProjectParams{
//		Name: "example-project",
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (p *DefaultProjectClient) Create(ctx context.Context, in *CreateProjectParams) (*Project, error) {
	if in == nil {
		return nil, fmt.Errorf("in (*CreateProjectParams) cannot be nil")
	}

	request := admin.CreateProjectRequest{
		ForceEncryptionWithCmek: in.ForceEncryptionWithCmek,
		MaxPods:                 in.MaxPods,
		Name:                    in.Name,
	}

	res, err := p.restClient.CreateProject(ctx, &admin.CreateProjectParams{XPineconeApiVersion: gen.PineconeApiVersion}, request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to create project: ")
	}

	var adminProject admin.Project
	err = json.NewDecoder(res.Body).Decode(&adminProject)
	if err != nil {
		return nil, fmt.Errorf("failed to decode create project response: %w", err)
	}

	return toProject(adminProject), nil
}

// UpdateProjectParams contains parameters for updating an existing project.
type UpdateProjectParams struct {
	// (Optional) The name of the new project.
	Name *string `json:"name,omitempty"`

	// (Optional) Whether to force encryption with a customer-managed encryption key (CMEK).
	// Once enabled, CMEK encryption cannot be disabled.
	ForceEncryptionWithCmek *bool `json:"force_encryption_with_cmek,omitempty"`

	// (Optional) The maximum number of Pods that can be created in the project.
	MaxPods *int `json:"max_pods,omitempty"`
}

// Update updates an existing project by ID.
//
// Parameters:
//   - ctx: The request context.
//   - projectId: The ID of the project to update.
//   - in: A pointer to [UpdateProjectParams] containing the updated project configuration.
//
// Returns the updated [Project] or an error.
//
// Example:
//
//	newName := "renamed-project"
//	project, err := adminClient.Project.Update(ctx, "project-id", &pinecone.UpdateProjectParams{
//		Name: &newName,
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (p *DefaultProjectClient) Update(ctx context.Context, projectId string, in *UpdateProjectParams) (*Project, error) {
	if in == nil {
		return nil, fmt.Errorf("in (*UpdateProjectParams) cannot be nil")
	}

	projectIdUUID, err := uuid.Parse(projectId)
	if err != nil {
		return nil, fmt.Errorf("invalid projectId: %w", err)
	}

	request := admin.UpdateProjectRequest{
		Name:                    in.Name,
		MaxPods:                 in.MaxPods,
		ForceEncryptionWithCmek: in.ForceEncryptionWithCmek,
	}

	res, err := p.restClient.UpdateProject(ctx, projectIdUUID, &admin.UpdateProjectParams{XPineconeApiVersion: gen.PineconeApiVersion}, request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to update project: ")
	}

	var adminProject admin.Project
	err = json.NewDecoder(res.Body).Decode(&adminProject)
	if err != nil {
		return nil, fmt.Errorf("failed to decode update project response: %w", err)
	}

	return toProject(adminProject), nil
}

// List lists all projects available to the authenticated service account.
//
// Parameters:
//   - ctx: The request context.
//
// Returns a slice of [Project] objects or an error.
//
// Example:
//
//	projects, err := adminClient.Project.List(ctx)
//	if err != nil {
//		log.Fatal(err)
//	}
func (p *DefaultProjectClient) List(ctx context.Context) ([]*Project, error) {
	res, err := p.restClient.ListProjects(ctx, &admin.ListProjectsParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to list projects: ")
	}

	var listResp struct {
		Data *[]admin.Project `json:"data,omitempty"`
	}
	err = json.NewDecoder(res.Body).Decode(&listResp)
	if err != nil {
		return nil, fmt.Errorf("failed to decode list projects response: %w", err)
	}

	var projects []*Project
	if listResp.Data != nil {
		projects = make([]*Project, len(*listResp.Data))
		for i, project := range *listResp.Data {
			projects[i] = toProject(project)
		}
	} else {
		projects = make([]*Project, 0)
	}

	return projects, nil
}

// Describe describes an existing project by ID.
//
// Parameters:
//   - ctx: The request context.
//   - projectId: The ID of the project to describe.
//
// Returns a pointer to a [Project] or an error.
//
// Example:
//
//	project, err := adminClient.Project.Describe(ctx, "project-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (p *DefaultProjectClient) Describe(ctx context.Context, projectId string) (*Project, error) {
	projectIdUUID, err := uuid.Parse(projectId)
	if err != nil {
		return nil, fmt.Errorf("invalid projectId: %w", err)
	}

	res, err := p.restClient.FetchProject(ctx, projectIdUUID, &admin.FetchProjectParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to describe project: ")
	}

	var adminProject admin.Project
	err = json.NewDecoder(res.Body).Decode(&adminProject)
	if err != nil {
		return nil, fmt.Errorf("failed to decode describe project response: %w", err)
	}

	return toProject(adminProject), nil
}

// Delete deletes a project by ID.
//
// The project's indexes, collections, backups, and assistants must be deleted first; otherwise the
// API returns an error. The project's API keys, quotas, and role bindings are deleted with it.
//
// Parameters:
//   - ctx: The request context.
//   - projectId: The ID of the project to delete.
//
// Returns an error if deletion fails.
//
// Example:
//
//	err := adminClient.Project.Delete(ctx, "project-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (p *DefaultProjectClient) Delete(ctx context.Context, projectId string) error {
	projectIdUUID, err := uuid.Parse(projectId)
	if err != nil {
		return fmt.Errorf("invalid projectId: %w", err)
	}

	res, err := p.restClient.DeleteProject(ctx, projectIdUUID, &admin.DeleteProjectParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return handleErrorResponseBody(res, "failed to delete project: ")
	}

	return nil
}

// List lists all organizations available to the authenticated service account.
//
// Parameters:
//   - ctx: The request context.
//
// Returns a slice of [Organization] objects or an error.
//
// Example:
//
//	orgs, err := adminClient.Organization.List(ctx)
//	if err != nil {
//		log.Fatal(err)
//	}
func (o *DefaultOrganizationClient) List(ctx context.Context) ([]*Organization, error) {
	res, err := o.restClient.ListOrganizations(ctx, &admin.ListOrganizationsParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to list organizations: ")
	}

	var listResp struct {
		Data *[]admin.Organization `json:"data,omitempty"`
	}
	err = json.NewDecoder(res.Body).Decode(&listResp)
	if err != nil {
		return nil, fmt.Errorf("failed to decode list organizations response: %w", err)
	}

	var organizations []*Organization
	if listResp.Data != nil {
		organizations = make([]*Organization, len(*listResp.Data))
		for i, org := range *listResp.Data {
			organizations[i] = toOrganization(org)
		}
	} else {
		organizations = make([]*Organization, 0)
	}

	return organizations, nil
}

// Describe describes an organization by ID.
//
// Parameters:
//   - ctx: The request context.
//   - organizationId: The ID of the organization to describe.
//
// Returns a pointer to an [Organization] or an error.
//
// Example:
//
//	org, err := adminClient.Organization.Describe(ctx, "organization-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (o *DefaultOrganizationClient) Describe(ctx context.Context, organizationId string) (*Organization, error) {
	if organizationId == "" {
		return nil, fmt.Errorf("you must provide an organizationId to describe an organization")
	}
	res, err := o.restClient.FetchOrganization(ctx, organizationId, &admin.FetchOrganizationParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to describe organization: ")
	}

	var adminOrganization admin.Organization
	err = json.NewDecoder(res.Body).Decode(&adminOrganization)
	if err != nil {
		return nil, fmt.Errorf("failed to decode describe organization response: %w", err)
	}

	return toOrganization(adminOrganization), nil
}

// UpdateOrganizationParams contains parameters for updating an existing organization.
type UpdateOrganizationParams struct {
	// (Optional) The new name of the organization.
	Name *string `json:"name"`
}

// Update updates an existing organization by ID.
//
// Parameters:
//   - ctx: The request context.
//   - organizationId: The ID of the organization to update.
//   - in: A pointer to [UpdateOrganizationParams] containing updated fields.
//
// Returns the updated [Organization] or an error.
//
// Example:
//
//	newName := "Renamed Org"
//	org, err := adminClient.Organization.Update(ctx, "organization-id", &pinecone.UpdateOrganizationParams{
//		Name: &newName,
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (o *DefaultOrganizationClient) Update(ctx context.Context, organizationId string, in *UpdateOrganizationParams) (*Organization, error) {
	if in == nil {
		return nil, fmt.Errorf("in (*UpdateOrganizationParams) cannot be nil")
	}
	if organizationId == "" {
		return nil, fmt.Errorf("you must provide an organizationId to update an organization")
	}

	request := admin.UpdateOrganizationRequest{
		Name: in.Name,
	}

	res, err := o.restClient.UpdateOrganization(ctx, organizationId, &admin.UpdateOrganizationParams{XPineconeApiVersion: gen.PineconeApiVersion}, request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to update organization: ")
	}

	var adminOrganization admin.Organization
	err = json.NewDecoder(res.Body).Decode(&adminOrganization)
	if err != nil {
		return nil, fmt.Errorf("failed to decode update organization response: %w", err)
	}

	return toOrganization(adminOrganization), nil
}

// Delete deletes an organization by ID. Deletion is permanent.
//
// The organization must be on the Free plan, have an active payment status with no outstanding
// invoices, and have no remaining projects; otherwise the API returns an error.
//
// Parameters:
//   - ctx: The request context.
//   - organizationId: The ID of the organization to delete.
//
// Returns an error if deletion fails.
//
// Example:
//
//	err := adminClient.Organization.Delete(ctx, "organization-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (o *DefaultOrganizationClient) Delete(ctx context.Context, organizationId string) error {
	if organizationId == "" {
		return fmt.Errorf("you must provide an organizationId to delete an organization")
	}
	res, err := o.restClient.DeleteOrganization(ctx, organizationId, &admin.DeleteOrganizationParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return handleErrorResponseBody(res, "failed to delete organization: ")
	}
	return nil
}

// CreateAPIKeyParams contains parameters for creating a new API key.
type CreateAPIKeyParams struct {
	// The name of the API key. The name must be 1-80 characters long.
	Name string `json:"name"`

	// (Optional) The roles to create the API key with.
	// Expected values: "ProjectEditor", "ProjectViewer", "ControlPlaneEditor", "ControlPlaneViewer", "DataPlaneEditor", "DataPlaneViewer"
	// Default is `["ProjectEditor"]`.
	Roles *[]string `json:"roles,omitempty"`
}

// Create creates a new API key.
//
// The returned [APIKeyWithSecret] contains the key's secret Value, which is returned only once and
// cannot be retrieved later. Store it securely and never log it.
//
// Parameters:
//   - ctx: The request context.
//   - projectId: The ID of the project in which to create the API key.
//   - in: A pointer to [CreateAPIKeyParams] containing the API key configuration.
//
// Returns a pointer to an [APIKeyWithSecret] or an error.
//
// Example:
//
//	apiKeyWithSecret, err := adminClient.APIKey.Create(ctx, "project-id", &pinecone.CreateAPIKeyParams{
//		Name: "my-api-key",
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (a *DefaultApiKeyClient) Create(ctx context.Context, projectId string, in *CreateAPIKeyParams) (*APIKeyWithSecret, error) {
	if in == nil {
		return nil, fmt.Errorf("in (*CreateAPIKeyParams) cannot be nil")
	}

	request := admin.CreateAPIKeyRequest{
		Name:  in.Name,
		Roles: in.Roles,
	}

	projectIdUUID, err := uuid.Parse(projectId)
	if err != nil {
		return nil, fmt.Errorf("invalid projectId: %w", err)
	}

	res, err := a.restClient.CreateApiKey(ctx, projectIdUUID, &admin.CreateApiKeyParams{XPineconeApiVersion: gen.PineconeApiVersion}, request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to create api key: ")
	}

	var adminApiKey admin.APIKeyWithSecret
	err = json.NewDecoder(res.Body).Decode(&adminApiKey)
	if err != nil {
		return nil, fmt.Errorf("failed to decode create api key response: %w", err)
	}

	return toAPIKeyWithSecret(adminApiKey), nil
}

// UpdateAPIKeyParams contains parameters for updating an existing API key.
type UpdateAPIKeyParams struct {
	// (Optional) A new name for the API key. The name must be 1-80 characters long. If omitted, the name will not be updated.
	Name *string `json:"name,omitempty"`

	// (Optional) A new set of roles for the API key. Existing roles will be removed if not included.
	// Expected values: "ProjectEditor", "ProjectViewer", "ControlPlaneEditor", "ControlPlaneViewer",
	// "DataPlaneEditor", "DataPlaneViewer".
	// If this field is omitted, the roles will not be updated.
	Roles *[]string `json:"roles,omitempty"`
}

// Update updates an existing API key by ID.
//
// Parameters:
//   - ctx: The request context.
//   - apiKeyId: The ID of the API key to update.
//   - in: A pointer to [UpdateAPIKeyParams] containing updated fields.
//
// Returns the updated [APIKey] or an error.
//
// Example:
//
//	newName := "updated-name"
//	apiKey, err := adminClient.APIKey.Update(ctx, "api-key-id", &pinecone.UpdateAPIKeyParams{
//		Name: &newName,
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (a *DefaultApiKeyClient) Update(ctx context.Context, apiKeyId string, in *UpdateAPIKeyParams) (*APIKey, error) {
	if in == nil {
		return nil, fmt.Errorf("in (*UpdateAPIKeyParams) cannot be nil")
	}

	apiKeyIdUUID, err := uuid.Parse(apiKeyId)
	if err != nil {
		return nil, fmt.Errorf("invalid apiKeyId: %w", err)
	}

	request := admin.UpdateAPIKeyRequest{
		Name:  in.Name,
		Roles: in.Roles,
	}

	res, err := a.restClient.UpdateApiKey(ctx, apiKeyIdUUID, &admin.UpdateApiKeyParams{XPineconeApiVersion: gen.PineconeApiVersion}, request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to update api key: ")
	}

	var adminApiKey admin.APIKey
	err = json.NewDecoder(res.Body).Decode(&adminApiKey)
	if err != nil {
		return nil, fmt.Errorf("failed to decode update api key response: %w", err)
	}

	return toAPIKey(adminApiKey), nil
}

// List lists all API keys within a project by project ID.
//
// Parameters:
//   - ctx: The request context.
//   - projectId: The ID of the project to list API keys for.
//
// Returns a slice of [APIKey] objects or an error.
//
// Example:
//
//	apiKeys, err := adminClient.APIKey.List(ctx, "project-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (a *DefaultApiKeyClient) List(ctx context.Context, projectId string) ([]*APIKey, error) {
	projectIdUUID, err := uuid.Parse(projectId)
	if err != nil {
		return nil, fmt.Errorf("invalid projectId: %w", err)
	}

	res, err := a.restClient.ListProjectApiKeys(ctx, projectIdUUID, &admin.ListProjectApiKeysParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to list api keys: ")
	}

	var listResp struct {
		Data *[]admin.APIKey `json:"data,omitempty"`
	}
	err = json.NewDecoder(res.Body).Decode(&listResp)
	if err != nil {
		return nil, fmt.Errorf("failed to decode list api keys response: %w", err)
	}

	var apiKeys []*APIKey
	if listResp.Data != nil {
		apiKeys = make([]*APIKey, len(*listResp.Data))
		for i, apiKey := range *listResp.Data {
			apiKeys[i] = toAPIKey(apiKey)
		}
	} else {
		apiKeys = make([]*APIKey, 0)
	}

	return apiKeys, nil
}

// Describe describes an API key by ID.
//
// Parameters:
//   - ctx: The request context.
//   - apiKeyId: The ID of the API key to describe.
//
// Returns a pointer to an [APIKey] or an error.
//
// Example:
//
//	apiKey, err := adminClient.APIKey.Describe(ctx, "api-key-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (a *DefaultApiKeyClient) Describe(ctx context.Context, apiKeyId string) (*APIKey, error) {
	apiKeyIdUUID, err := uuid.Parse(apiKeyId)
	if err != nil {
		return nil, fmt.Errorf("invalid apiKeyId: %w", err)
	}

	res, err := a.restClient.FetchApiKey(ctx, apiKeyIdUUID, &admin.FetchApiKeyParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to describe api key: ")
	}

	var adminApiKey admin.APIKey
	err = json.NewDecoder(res.Body).Decode(&adminApiKey)
	if err != nil {
		return nil, fmt.Errorf("failed to decode describe api key response: %w", err)
	}

	return toAPIKey(adminApiKey), nil
}

// Delete deletes an API key by ID.
//
// Parameters:
//   - ctx: The request context.
//   - apiKeyId: The ID of the API key to delete.
//
// Returns an error if deletion fails.
//
// Example:
//
//	err := adminClient.APIKey.Delete(ctx, "api-key-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (a *DefaultApiKeyClient) Delete(ctx context.Context, apiKeyId string) error {
	apiKeyIdUUID, err := uuid.Parse(apiKeyId)
	if err != nil {
		return fmt.Errorf("invalid apiKeyId: %w", err)
	}

	res, err := a.restClient.DeleteApiKey(ctx, apiKeyIdUUID, &admin.DeleteApiKeyParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return handleErrorResponseBody(res, "failed to delete api key: ")
	}

	return nil
}

// CreateRoleBindingParams contains parameters for creating a new role binding.
type CreateRoleBindingParams struct {
	// The ID of the principal to grant the role to. The format depends on PrincipalType.
	PrincipalId string `json:"principal_id"`

	// The kind of principal that receives permissions from the role binding.
	PrincipalType PrincipalType `json:"principal_type"`

	// The kind of resource scope the role binding applies to.
	ResourceType ResourceType `json:"resource_type"`

	// The role to assign to the principal at the resource scope.
	// Expected "organization"-scoped values: "OrgOwner", "OrgManager", "OrgBillingAdmin", "OrgMember".
	// Expected "project"-scoped values: "ProjectOwner", "ProjectManager", "ProjectMember", "ProjectEditor", "ProjectViewer", "ControlPlaneEditor", "ControlPlaneViewer", "DataPlaneEditor", "DataPlaneViewer".
	Role string `json:"role"`

	// (Optional) The ID of the project the binding applies to. Required when
	// ResourceType is "project"; omit for "organization" scope.
	ResourceId *string `json:"resource_id,omitempty"`
}

// Create creates a new role binding, granting a role to a principal at an organization or project scope.
//
// Parameters:
//   - ctx: The request context.
//   - in: A pointer to [CreateRoleBindingParams] containing the role binding configuration.
//
// Returns a pointer to a [RoleBinding] or an error.
//
// Example:
//
//	roleBinding, err := adminClient.RoleBinding.Create(ctx, &pinecone.CreateRoleBindingParams{
//		PrincipalId:   "service-account-id",
//		PrincipalType: pinecone.PrincipalTypeServiceAccount,
//		ResourceType:  pinecone.ResourceTypeOrganization,
//		Role:          "OrgMember",
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (r *DefaultRoleBindingClient) Create(ctx context.Context, in *CreateRoleBindingParams) (*RoleBinding, error) {
	if in == nil {
		return nil, fmt.Errorf("in (*CreateRoleBindingParams) cannot be nil")
	}

	request := admin.CreateRoleBindingRequest{
		PrincipalId:   in.PrincipalId,
		PrincipalType: string(in.PrincipalType),
		ResourceType:  string(in.ResourceType),
		ResourceId:    in.ResourceId,
		Role:          in.Role,
	}

	res, err := r.restClient.CreateRoleBinding(ctx, &admin.CreateRoleBindingParams{XPineconeApiVersion: gen.PineconeApiVersion}, request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to create role binding: ")
	}

	var adminRoleBinding admin.RoleBinding
	err = json.NewDecoder(res.Body).Decode(&adminRoleBinding)
	if err != nil {
		return nil, fmt.Errorf("failed to decode create role binding response: %w", err)
	}

	return toRoleBinding(adminRoleBinding), nil
}

// ListRoleBindingsParams contains the query parameters used when listing role bindings.
// All fields are optional filters. PrincipalType is required when PrincipalId is set,
// and ResourceType is required when ResourceId is set.
type ListRoleBindingsParams struct {
	// (Optional) Filter by principal type. Required when PrincipalId is set.
	PrincipalType *PrincipalType `json:"principal_type,omitempty"`

	// (Optional) Filter by principal ID. Requires PrincipalType.
	PrincipalId *string `json:"principal_id,omitempty"`

	// (Optional) Filter by resource type. Required when ResourceId is set.
	ResourceType *ResourceType `json:"resource_type,omitempty"`

	// (Optional) Filter by resource ID. Requires ResourceType.
	ResourceId *string `json:"resource_id,omitempty"`

	// (Optional) Filter by role.
	Role *string `json:"role,omitempty"`

	// (Optional) The maximum number of role bindings to return per page, from 1 to 100. Defaults to 100.
	Limit *int `json:"limit,omitempty"`

	// (Optional) The Pagination.Next value from a previous response, used to fetch the following
	// page. Reuse the same filters and Limit as the request that produced it; changing them can skip
	// or repeat results.
	PaginationToken *string `json:"pagination_token,omitempty"`
}

// List lists role bindings, optionally filtered by principal, resource, or role.
//
// Parameters:
//   - ctx: The request context.
//   - in: A pointer to [ListRoleBindingsParams] containing optional filters. May be nil to list with defaults.
//
// Returns a pointer to a [RoleBindingList] or an error.
//
// Example:
//
//	principalType := pinecone.PrincipalTypeServiceAccount
//	principalId := "service-account-id"
//	roleBindings, err := adminClient.RoleBinding.List(ctx, &pinecone.ListRoleBindingsParams{
//		PrincipalType: &principalType,
//		PrincipalId:   &principalId,
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (r *DefaultRoleBindingClient) List(ctx context.Context, in *ListRoleBindingsParams) (*RoleBindingList, error) {
	params := &admin.ListRoleBindingsParams{XPineconeApiVersion: gen.PineconeApiVersion}
	if in != nil {
		if in.PrincipalType != nil {
			principalType := string(*in.PrincipalType)
			params.PrincipalType = &principalType
		}
		if in.ResourceType != nil {
			resourceType := string(*in.ResourceType)
			params.ResourceType = &resourceType
		}
		params.PrincipalId = in.PrincipalId
		params.ResourceId = in.ResourceId
		params.Role = in.Role
		params.Limit = in.Limit
		params.PaginationToken = in.PaginationToken
	}

	res, err := r.restClient.ListRoleBindings(ctx, params)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to list role bindings: ")
	}

	var adminRoleBindingList admin.RoleBindingList
	err = json.NewDecoder(res.Body).Decode(&adminRoleBindingList)
	if err != nil {
		return nil, fmt.Errorf("failed to decode list role bindings response: %w", err)
	}

	return toRoleBindingList(adminRoleBindingList), nil
}

// Describe describes a role binding by ID.
//
// Parameters:
//   - ctx: The request context.
//   - roleBindingId: The ID of the role binding to describe.
//
// Returns a pointer to a [RoleBinding] or an error.
//
// Example:
//
//	roleBinding, err := adminClient.RoleBinding.Describe(ctx, "role-binding-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (r *DefaultRoleBindingClient) Describe(ctx context.Context, roleBindingId string) (*RoleBinding, error) {
	roleBindingIdUUID, err := uuid.Parse(roleBindingId)
	if err != nil {
		return nil, fmt.Errorf("invalid roleBindingId: %w", err)
	}

	res, err := r.restClient.FetchRoleBinding(ctx, roleBindingIdUUID, &admin.FetchRoleBindingParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to describe role binding: ")
	}

	var adminRoleBinding admin.RoleBinding
	err = json.NewDecoder(res.Body).Decode(&adminRoleBinding)
	if err != nil {
		return nil, fmt.Errorf("failed to decode describe role binding response: %w", err)
	}

	return toRoleBinding(adminRoleBinding), nil
}

// Delete deletes a role binding by ID.
//
// The API returns an error if the binding cannot be removed, including when it is the
// last "OrgOwner" binding in the organization, or the last organization-membership
// binding for a principal that still has other bindings. To remove a pending invite,
// delete the invite instead of its bindings.
//
// Parameters:
//   - ctx: The request context.
//   - roleBindingId: The ID of the role binding to delete.
//
// Returns an error if deletion fails.
//
// Example:
//
//	err := adminClient.RoleBinding.Delete(ctx, "role-binding-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (r *DefaultRoleBindingClient) Delete(ctx context.Context, roleBindingId string) error {
	roleBindingIdUUID, err := uuid.Parse(roleBindingId)
	if err != nil {
		return fmt.Errorf("invalid roleBindingId: %w", err)
	}

	res, err := r.restClient.DeleteRoleBinding(ctx, roleBindingIdUUID, &admin.DeleteRoleBindingParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return handleErrorResponseBody(res, "failed to delete role binding: ")
	}

	return nil
}

// CreateServiceAccountParams contains parameters for creating a new service account.
type CreateServiceAccountParams struct {
	// The human-readable name of the service account. The name must be 1-80 characters long.
	Name string `json:"name"`

	// (Optional) Initial role bindings for the service account. Omitting the field or
	// passing an empty slice creates the service account with no role bindings; roles
	// can be added later via [RoleBindingClient].
	RoleBindings []RoleBindingInput `json:"role_bindings,omitempty"`
}

// Create creates a new service account.
//
// The returned [ServiceAccountWithSecret] contains the OAuth client secret, which is
// returned only once and cannot be retrieved later. Store it securely and never log it.
//
// Parameters:
//   - ctx: The request context.
//   - in: A pointer to [CreateServiceAccountParams] containing the service account configuration.
//
// Returns a pointer to a [ServiceAccountWithSecret] or an error.
//
// Example:
//
//	serviceAccountWithSecret, err := adminClient.ServiceAccount.Create(ctx, &pinecone.CreateServiceAccountParams{
//		Name: "my-service-account",
//		RoleBindings: []pinecone.RoleBindingInput{
//			{ResourceType: pinecone.ResourceTypeOrganization, Role: "OrgMember"},
//		},
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (s *DefaultServiceAccountClient) Create(ctx context.Context, in *CreateServiceAccountParams) (*ServiceAccountWithSecret, error) {
	if in == nil {
		return nil, fmt.Errorf("in (*CreateServiceAccountParams) cannot be nil")
	}

	request := admin.CreateServiceAccountRequest{
		Name: in.Name,
	}
	if in.RoleBindings != nil {
		roleBindings := make([]admin.RoleBindingInput, len(in.RoleBindings))
		for i, roleBinding := range in.RoleBindings {
			roleBindings[i] = toRoleBindingInput(roleBinding)
		}
		request.RoleBindings = &roleBindings
	}

	res, err := s.restClient.CreateServiceAccount(ctx, &admin.CreateServiceAccountParams{XPineconeApiVersion: gen.PineconeApiVersion}, request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to create service account: ")
	}

	var adminServiceAccount admin.ServiceAccountWithSecret
	err = json.NewDecoder(res.Body).Decode(&adminServiceAccount)
	if err != nil {
		return nil, fmt.Errorf("failed to decode create service account response: %w", err)
	}

	return toServiceAccountWithSecret(adminServiceAccount), nil
}

// UpdateServiceAccountParams contains parameters for updating an existing service account.
type UpdateServiceAccountParams struct {
	// (Optional) A new name for the service account. The name must be 1-80 characters long.
	// If omitted, the name is unchanged.
	Name *string `json:"name,omitempty"`
}

// Update updates an existing service account by ID.
//
// Parameters:
//   - ctx: The request context.
//   - serviceAccountId: The ID of the service account to update.
//   - in: A pointer to [UpdateServiceAccountParams] containing updated fields.
//
// Returns the updated [ServiceAccount] or an error.
//
// Example:
//
//	newName := "renamed-service-account"
//	serviceAccount, err := adminClient.ServiceAccount.Update(ctx, "service-account-id", &pinecone.UpdateServiceAccountParams{
//		Name: &newName,
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (s *DefaultServiceAccountClient) Update(ctx context.Context, serviceAccountId string, in *UpdateServiceAccountParams) (*ServiceAccount, error) {
	if in == nil {
		return nil, fmt.Errorf("in (*UpdateServiceAccountParams) cannot be nil")
	}

	serviceAccountIdUUID, err := uuid.Parse(serviceAccountId)
	if err != nil {
		return nil, fmt.Errorf("invalid serviceAccountId: %w", err)
	}

	request := admin.UpdateServiceAccountRequest{
		Name: in.Name,
	}

	res, err := s.restClient.UpdateServiceAccount(ctx, serviceAccountIdUUID, &admin.UpdateServiceAccountParams{XPineconeApiVersion: gen.PineconeApiVersion}, request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to update service account: ")
	}

	var adminServiceAccount admin.ServiceAccount
	err = json.NewDecoder(res.Body).Decode(&adminServiceAccount)
	if err != nil {
		return nil, fmt.Errorf("failed to decode update service account response: %w", err)
	}

	return toServiceAccount(adminServiceAccount), nil
}

// ListServiceAccountsParams contains the query parameters used when listing service accounts.
type ListServiceAccountsParams struct {
	// (Optional) The maximum number of service accounts to return per page, from 1 to 100. Defaults to 100.
	Limit *int `json:"limit,omitempty"`

	// (Optional) The Pagination.Next value from a previous response, used to fetch the following
	// page. Reuse the same filters and Limit as the request that produced it; changing them can skip
	// or repeat results.
	PaginationToken *string `json:"pagination_token,omitempty"`
}

// List lists all service accounts within the organization.
//
// Parameters:
//   - ctx: The request context.
//   - in: A pointer to [ListServiceAccountsParams] containing pagination options. May be nil to list with defaults.
//
// Returns a pointer to a [ServiceAccountList] or an error.
//
// Example:
//
//	serviceAccounts, err := adminClient.ServiceAccount.List(ctx, nil)
//	if err != nil {
//		log.Fatal(err)
//	}
func (s *DefaultServiceAccountClient) List(ctx context.Context, in *ListServiceAccountsParams) (*ServiceAccountList, error) {
	params := &admin.ListServiceAccountsParams{XPineconeApiVersion: gen.PineconeApiVersion}
	if in != nil {
		params.Limit = in.Limit
		params.PaginationToken = in.PaginationToken
	}

	res, err := s.restClient.ListServiceAccounts(ctx, params)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to list service accounts: ")
	}

	var adminServiceAccountList admin.ServiceAccountList
	err = json.NewDecoder(res.Body).Decode(&adminServiceAccountList)
	if err != nil {
		return nil, fmt.Errorf("failed to decode list service accounts response: %w", err)
	}

	return toServiceAccountList(adminServiceAccountList), nil
}

// Describe describes a service account by ID.
//
// Parameters:
//   - ctx: The request context.
//   - serviceAccountId: The ID of the service account to describe.
//
// Returns a pointer to a [ServiceAccount] or an error.
//
// Example:
//
//	serviceAccount, err := adminClient.ServiceAccount.Describe(ctx, "service-account-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (s *DefaultServiceAccountClient) Describe(ctx context.Context, serviceAccountId string) (*ServiceAccount, error) {
	serviceAccountIdUUID, err := uuid.Parse(serviceAccountId)
	if err != nil {
		return nil, fmt.Errorf("invalid serviceAccountId: %w", err)
	}

	res, err := s.restClient.FetchServiceAccount(ctx, serviceAccountIdUUID, &admin.FetchServiceAccountParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to describe service account: ")
	}

	var adminServiceAccount admin.ServiceAccount
	err = json.NewDecoder(res.Body).Decode(&adminServiceAccount)
	if err != nil {
		return nil, fmt.Errorf("failed to decode describe service account response: %w", err)
	}

	return toServiceAccount(adminServiceAccount), nil
}

// RotateSecret rotates the OAuth client secret for a service account by ID.
//
// The returned [ServiceAccountWithSecret] contains the new secret, which is returned
// only once and cannot be retrieved later. Store it securely and never log it. The
// previous secret is invalidated. Access tokens already issued with the previous secret remain
// valid until they expire. An [AdminClient] created with the previous secret fails once it next
// needs to refresh its token; create a new client with the new secret.
//
// Parameters:
//   - ctx: The request context.
//   - serviceAccountId: The ID of the service account whose secret should be rotated.
//
// Returns a pointer to a [ServiceAccountWithSecret] or an error.
//
// Example:
//
//	serviceAccountWithSecret, err := adminClient.ServiceAccount.RotateSecret(ctx, "service-account-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (s *DefaultServiceAccountClient) RotateSecret(ctx context.Context, serviceAccountId string) (*ServiceAccountWithSecret, error) {
	serviceAccountIdUUID, err := uuid.Parse(serviceAccountId)
	if err != nil {
		return nil, fmt.Errorf("invalid serviceAccountId: %w", err)
	}

	res, err := s.restClient.RotateServiceAccountSecret(ctx, serviceAccountIdUUID, &admin.RotateServiceAccountSecretParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to rotate service account secret: ")
	}

	var adminServiceAccount admin.ServiceAccountWithSecret
	err = json.NewDecoder(res.Body).Decode(&adminServiceAccount)
	if err != nil {
		return nil, fmt.Errorf("failed to decode rotate service account secret response: %w", err)
	}

	return toServiceAccountWithSecret(adminServiceAccount), nil
}

// Delete deletes a service account by ID.
//
// The service account's role bindings are deleted, and OAuth tokens minted by the
// service account are revoked within a few seconds.
//
// Parameters:
//   - ctx: The request context.
//   - serviceAccountId: The ID of the service account to delete.
//
// Returns an error if deletion fails.
//
// Example:
//
//	err := adminClient.ServiceAccount.Delete(ctx, "service-account-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (s *DefaultServiceAccountClient) Delete(ctx context.Context, serviceAccountId string) error {
	serviceAccountIdUUID, err := uuid.Parse(serviceAccountId)
	if err != nil {
		return fmt.Errorf("invalid serviceAccountId: %w", err)
	}

	res, err := s.restClient.DeleteServiceAccount(ctx, serviceAccountIdUUID, &admin.DeleteServiceAccountParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return handleErrorResponseBody(res, "failed to delete service account: ")
	}

	return nil
}

// CreateInviteParams contains parameters for creating and sending a new invite.
type CreateInviteParams struct {
	// The email address to invite.
	Email string `json:"email"`

	// Role bindings for the invitee. Required: [InviteClient.Create] returns an error without
	// sending the request when it's empty. Must include at least one organization-scoped
	// binding that grants organization membership (e.g. "OrgOwner", "OrgManager",
	// "OrgBillingAdmin", or "OrgMember"); project-scoped bindings are optional.
	RoleBindings []RoleBindingInput `json:"role_bindings"`
}

// Create creates and sends a new invite to join the organization.
//
// The API returns an error if a pending or expired invite already exists for the email
// (use [InviteClient.Resend] instead), or if the email already belongs to a member
// of the organization (manage that user's roles via [RoleBindingClient] instead).
//
// Parameters:
//   - ctx: The request context.
//   - in: A pointer to [CreateInviteParams] containing the invite configuration.
//
// Returns a pointer to an [Invite] or an error.
//
// Example:
//
//	invite, err := adminClient.Invite.Create(ctx, &pinecone.CreateInviteParams{
//		Email: "teammate@example.com",
//		RoleBindings: []pinecone.RoleBindingInput{
//			{ResourceType: pinecone.ResourceTypeOrganization, Role: "OrgMember"},
//		},
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
func (i *DefaultInviteClient) Create(ctx context.Context, in *CreateInviteParams) (*Invite, error) {
	if in == nil {
		return nil, fmt.Errorf("in (*CreateInviteParams) cannot be nil")
	}
	if len(in.RoleBindings) == 0 {
		return nil, fmt.Errorf("you must provide at least one role binding in RoleBindings to create an invite")
	}

	roleBindings := make([]admin.RoleBindingInput, len(in.RoleBindings))
	for idx, roleBinding := range in.RoleBindings {
		roleBindings[idx] = toRoleBindingInput(roleBinding)
	}

	request := admin.CreateInviteRequest{
		Email:        openapi_types.Email(in.Email),
		RoleBindings: roleBindings,
	}

	res, err := i.restClient.CreateInvite(ctx, &admin.CreateInviteParams{XPineconeApiVersion: gen.PineconeApiVersion}, request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to create invite: ")
	}

	var adminInvite admin.Invite
	err = json.NewDecoder(res.Body).Decode(&adminInvite)
	if err != nil {
		return nil, fmt.Errorf("failed to decode create invite response: %w", err)
	}

	return toInvite(adminInvite), nil
}

// ListInvitesParams contains the query parameters used when listing invites.
type ListInvitesParams struct {
	// (Optional) The maximum number of invites to return per page, from 1 to 100. Defaults to 100.
	Limit *int `json:"limit,omitempty"`

	// (Optional) The Pagination.Next value from a previous response, used to fetch the following
	// page. Reuse the same filters and Limit as the request that produced it; changing them can skip
	// or repeat results.
	PaginationToken *string `json:"pagination_token,omitempty"`
}

// List lists invites in the organization.
//
// List returns only "pending" and "expired" invites; a "processed" invite is
// returned only when fetching a single invite by ID with [InviteClient.Describe].
//
// Parameters:
//   - ctx: The request context.
//   - in: A pointer to [ListInvitesParams] containing pagination options. May be nil to list with defaults.
//
// Returns a pointer to an [InviteList] or an error.
//
// Example:
//
//	invites, err := adminClient.Invite.List(ctx, nil)
//	if err != nil {
//		log.Fatal(err)
//	}
func (i *DefaultInviteClient) List(ctx context.Context, in *ListInvitesParams) (*InviteList, error) {
	params := &admin.ListInvitesParams{XPineconeApiVersion: gen.PineconeApiVersion}
	if in != nil {
		params.Limit = in.Limit
		params.PaginationToken = in.PaginationToken
	}

	res, err := i.restClient.ListInvites(ctx, params)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to list invites: ")
	}

	var adminInviteList admin.InviteList
	err = json.NewDecoder(res.Body).Decode(&adminInviteList)
	if err != nil {
		return nil, fmt.Errorf("failed to decode list invites response: %w", err)
	}

	return toInviteList(adminInviteList), nil
}

// Describe describes an invite by ID.
//
// Parameters:
//   - ctx: The request context.
//   - inviteId: The ID of the invite to describe.
//
// Returns a pointer to an [Invite] or an error.
//
// Example:
//
//	invite, err := adminClient.Invite.Describe(ctx, "invite-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (i *DefaultInviteClient) Describe(ctx context.Context, inviteId string) (*Invite, error) {
	inviteIdUUID, err := uuid.Parse(inviteId)
	if err != nil {
		return nil, fmt.Errorf("invalid inviteId: %w", err)
	}

	res, err := i.restClient.FetchInvite(ctx, inviteIdUUID, &admin.FetchInviteParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to describe invite: ")
	}

	var adminInvite admin.Invite
	err = json.NewDecoder(res.Body).Decode(&adminInvite)
	if err != nil {
		return nil, fmt.Errorf("failed to decode describe invite response: %w", err)
	}

	return toInvite(adminInvite), nil
}

// Resend resends an existing invite by ID, resending the invite email and extending the
// invite's expiration to seven days from now.
//
// Resending an expired invite is allowed and returns it to "pending" status. Resending
// an already-accepted (processed) invite returns an error.
//
// Parameters:
//   - ctx: The request context.
//   - inviteId: The ID of the invite to resend.
//
// Returns the updated [Invite] or an error.
//
// Example:
//
//	invite, err := adminClient.Invite.Resend(ctx, "invite-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (i *DefaultInviteClient) Resend(ctx context.Context, inviteId string) (*Invite, error) {
	inviteIdUUID, err := uuid.Parse(inviteId)
	if err != nil {
		return nil, fmt.Errorf("invalid inviteId: %w", err)
	}

	res, err := i.restClient.ResendInvite(ctx, inviteIdUUID, &admin.ResendInviteParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to resend invite: ")
	}

	var adminInvite admin.Invite
	err = json.NewDecoder(res.Body).Decode(&adminInvite)
	if err != nil {
		return nil, fmt.Errorf("failed to decode resend invite response: %w", err)
	}

	return toInvite(adminInvite), nil
}

// Delete deletes an invite by ID.
//
// Parameters:
//   - ctx: The request context.
//   - inviteId: The ID of the invite to delete.
//
// Returns an error if deletion fails.
//
// Example:
//
//	err := adminClient.Invite.Delete(ctx, "invite-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (i *DefaultInviteClient) Delete(ctx context.Context, inviteId string) error {
	inviteIdUUID, err := uuid.Parse(inviteId)
	if err != nil {
		return fmt.Errorf("invalid inviteId: %w", err)
	}

	res, err := i.restClient.DeleteInvite(ctx, inviteIdUUID, &admin.DeleteInviteParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return handleErrorResponseBody(res, "failed to delete invite: ")
	}

	return nil
}

// ListUsersParams contains the query parameters used when listing users.
type ListUsersParams struct {
	// (Optional) Case-insensitive filter on the user's email address.
	Email *string `json:"email,omitempty"`

	// (Optional) The maximum number of users to return per page, from 1 to 100. Defaults to 100.
	Limit *int `json:"limit,omitempty"`

	// (Optional) The Pagination.Next value from a previous response, used to fetch the following
	// page. Reuse the same filters and Limit as the request that produced it; changing them can skip
	// or repeat results.
	PaginationToken *string `json:"pagination_token,omitempty"`
}

// List lists users in the organization, optionally filtered by email.
//
// Parameters:
//   - ctx: The request context.
//   - in: A pointer to [ListUsersParams] containing optional filters and pagination options. May be nil to list with defaults.
//
// Returns a pointer to a [UserList] or an error.
//
// Example:
//
//	users, err := adminClient.User.List(ctx, nil)
//	if err != nil {
//		log.Fatal(err)
//	}
func (u *DefaultUserClient) List(ctx context.Context, in *ListUsersParams) (*UserList, error) {
	params := &admin.ListUsersParams{XPineconeApiVersion: gen.PineconeApiVersion}
	if in != nil {
		if in.Email != nil {
			email := openapi_types.Email(*in.Email)
			params.Email = &email
		}
		params.Limit = in.Limit
		params.PaginationToken = in.PaginationToken
	}

	res, err := u.restClient.ListUsers(ctx, params)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to list users: ")
	}

	var adminUserList admin.UserList
	err = json.NewDecoder(res.Body).Decode(&adminUserList)
	if err != nil {
		return nil, fmt.Errorf("failed to decode list users response: %w", err)
	}

	return toUserList(adminUserList), nil
}

// Describe describes a user by ID.
//
// Parameters:
//   - ctx: The request context.
//   - userId: The ID of the user to describe.
//
// Returns a pointer to a [User] or an error.
//
// Example:
//
//	user, err := adminClient.User.Describe(ctx, "user-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (u *DefaultUserClient) Describe(ctx context.Context, userId string) (*User, error) {
	userIdUUID, err := uuid.Parse(userId)
	if err != nil {
		return nil, fmt.Errorf("invalid userId: %w", err)
	}

	res, err := u.restClient.FetchUser(ctx, userIdUUID, &admin.FetchUserParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleErrorResponseBody(res, "failed to describe user: ")
	}

	var adminUser admin.User
	err = json.NewDecoder(res.Body).Decode(&adminUser)
	if err != nil {
		return nil, fmt.Errorf("failed to decode describe user response: %w", err)
	}

	return toUser(adminUser), nil
}

// Delete deletes a user by ID, removing them from the organization.
//
// Parameters:
//   - ctx: The request context.
//   - userId: The ID of the user to delete.
//
// Returns an error if deletion fails.
//
// Example:
//
//	err := adminClient.User.Delete(ctx, "user-id")
//	if err != nil {
//		log.Fatal(err)
//	}
func (u *DefaultUserClient) Delete(ctx context.Context, userId string) error {
	userIdUUID, err := uuid.Parse(userId)
	if err != nil {
		return fmt.Errorf("invalid userId: %w", err)
	}

	res, err := u.restClient.DeleteUser(ctx, userIdUUID, &admin.DeleteUserParams{XPineconeApiVersion: gen.PineconeApiVersion})
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return handleErrorResponseBody(res, "failed to delete user: ")
	}

	return nil
}

type authTokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
	TokenType   string `json:"token_type"`
	Scope       string `json:"scope"`
}

func getAuthToken(ctx context.Context, clientId string, clientSecret string, opts ...admin.ClientOption) (*authTokenResponse, error) {
	// build REST client for retrieving token
	authServer := "https://login.pinecone.io"
	tokenClient, err := admin.NewClient(authServer, opts...)
	if err != nil {
		return nil, err
	}

	// build authentication request
	serverURL, err := url.Parse(authServer)
	if err != nil {
		return nil, err
	}

	operationPath := "/oauth/token"
	if operationPath[0] == '/' {
		operationPath = "." + operationPath
	}

	queryURL, err := serverURL.Parse(operationPath)
	if err != nil {
		return nil, err
	}

	bodyMap := map[string]string{
		"client_id":     clientId,
		"client_secret": clientSecret,
		"grant_type":    "client_credentials",
		"audience":      "https://api.pinecone.io/",
	}

	body, err := json.Marshal(bodyMap)
	if err != nil {
		return nil, err
	}

	bodyReader := bytes.NewReader(body)
	req, err := http.NewRequest("POST", queryURL.String(), bodyReader)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(ctx)
	for _, edit := range tokenClient.RequestEditors {
		if err := edit(ctx, req); err != nil {
			return nil, err
		}
	}

	res, err := tokenClient.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if !isSuccessStatus(res.StatusCode) {
		return nil, handleAuthTokenErrorResponse(res)
	}

	var tokenResponse authTokenResponse
	err = json.NewDecoder(res.Body).Decode(&tokenResponse)
	if err != nil {
		return nil, fmt.Errorf("failed to decode auth token response: %w", err)
	}

	return &tokenResponse, nil
}

// handleAuthTokenErrorResponse reads the OAuth error shape, {"error", "error_description"}, which
// the token endpoint uses instead of the Pinecone API error shape.
func handleAuthTokenErrorResponse(res *http.Response) error {
	const prefix = "failed to get auth token: "
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("failed to read response body: %w", err)
	}

	var oauthErr struct {
		Error            *string `json:"error"`
		ErrorDescription string  `json:"error_description"`
	}
	if json.Unmarshal(body, &oauthErr) == nil && oauthErr.Error != nil {
		return formatError(errorResponseMap{
			StatusCode: res.StatusCode,
			Body:       string(body),
			ErrorCode:  *oauthErr.Error,
			Message:    prefix + valueOrFallback(oauthErr.ErrorDescription, *oauthErr.Error),
		})
	}

	res.Body = io.NopCloser(bytes.NewReader(body))
	return handleErrorResponseBody(res, prefix)
}

// buildAdminTokenOptions sends the SDK User-Agent and the API version on the OAuth token request,
// but not the caller's additional headers, which are meant for the Admin API.
func buildAdminTokenOptions(in NewAdminClientParams) []admin.ClientOption {
	sourceTag := ""
	if in.SourceTag != nil {
		sourceTag = *in.SourceTag
	}
	options := []admin.ClientOption{
		admin.WithRequestEditorFn(provider.NewHeaderProvider("User-Agent", useragent.BuildUserAgent(sourceTag)).Intercept),
		admin.WithRequestEditorFn(provider.NewHeaderProvider("X-Pinecone-Api-Version", gen.PineconeApiVersion).Intercept),
	}
	if in.RestClient != nil {
		options = append(options, admin.WithHTTPClient(in.RestClient))
	}
	return options
}

func buildAdminClientOptions(in NewAdminClientParams) []admin.ClientOption {
	clientOptions := []admin.ClientOption{}
	headerProviders := buildAdminClientProviderHeaders(in)
	for _, provider := range headerProviders {
		clientOptions = append(clientOptions, admin.WithRequestEditorFn(provider.Intercept))
	}

	// apply custom http client if provided
	if in.RestClient != nil {
		clientOptions = append(clientOptions, admin.WithHTTPClient(in.RestClient))
	}

	return clientOptions
}

func buildAdminClientProviderHeaders(in NewAdminClientParams) []*provider.CustomHeader {
	providers := []*provider.CustomHeader{}

	sourceTag := ""
	if in.SourceTag != nil {
		sourceTag = *in.SourceTag
	}

	// build and apply user agent header
	providers = append(providers, provider.NewHeaderProvider("User-Agent", useragent.BuildUserAgent(sourceTag)))
	// build and apply api version header
	providers = append(providers, provider.NewHeaderProvider("X-Pinecone-Api-Version", gen.PineconeApiVersion))

	// get headers from environment
	envAdditionalHeaders, hasEnvAdditionalHeaders := os.LookupEnv("PINECONE_ADDITIONAL_HEADERS")
	additionalHeaders := make(map[string]string)
	if hasEnvAdditionalHeaders {
		err := json.Unmarshal([]byte(envAdditionalHeaders), &additionalHeaders)
		if err != nil {
			log.Printf("failed to parse PINECONE_ADDITIONAL_HEADERS: %v", err)
		}
	}
	// merge headers from parameters if passed with additionalHeaders from environment
	if in.Headers != nil {
		for key, value := range *in.Headers {
			additionalHeaders[key] = value
		}
	}
	// create header providers
	for key, value := range additionalHeaders {
		providers = append(providers, provider.NewHeaderProvider(key, value))
	}

	return providers
}

func toProject(project admin.Project) *Project {
	return &Project{
		CreatedAt:               project.CreatedAt,
		ForceEncryptionWithCmek: project.ForceEncryptionWithCmek,
		Id:                      project.Id.String(),
		MaxPods:                 project.MaxPods,
		Name:                    project.Name,
		OrganizationId:          project.OrganizationId,
	}
}

func toOrganization(organization admin.Organization) *Organization {
	return &Organization{
		CreatedAt:     organization.CreatedAt,
		Id:            organization.Id,
		Name:          organization.Name,
		PaymentStatus: organization.PaymentStatus,
		Plan:          organization.Plan,
		SupportTier:   organization.SupportTier,
	}
}

func toAPIKey(apiKey admin.APIKey) *APIKey {
	return &APIKey{
		Id:        apiKey.Id.String(),
		Name:      derefOrDefault(apiKey.Name, ""),
		ProjectId: apiKey.ProjectId.String(),
		Roles:     apiKey.Roles,
		CreatedAt: apiKey.CreatedAt,
	}
}

func toAPIKeyWithSecret(apiKey admin.APIKeyWithSecret) *APIKeyWithSecret {
	return &APIKeyWithSecret{
		Key:   *toAPIKey(apiKey.Key),
		Value: apiKey.Value,
	}
}

func toRoleBinding(roleBinding admin.RoleBinding) *RoleBinding {
	return &RoleBinding{
		Id:            roleBinding.Id.String(),
		PrincipalId:   roleBinding.PrincipalId,
		PrincipalType: PrincipalType(roleBinding.PrincipalType),
		ResourceId:    roleBinding.ResourceId,
		ResourceType:  ResourceType(roleBinding.ResourceType),
		Role:          roleBinding.Role,
		CreatedAt:     roleBinding.CreatedAt,
	}
}

func toRoleBindingList(roleBindingList admin.RoleBindingList) *RoleBindingList {
	list := &RoleBindingList{
		Data: make([]*RoleBinding, len(roleBindingList.Data)),
	}
	for i, roleBinding := range roleBindingList.Data {
		list.Data[i] = toRoleBinding(roleBinding)
	}
	if roleBindingList.Pagination != nil {
		list.Pagination = paginationFromNext(derefOrDefault(roleBindingList.Pagination.Next, ""))
	}
	return list
}

func toRoleBindingInput(roleBindingInput RoleBindingInput) admin.RoleBindingInput {
	return admin.RoleBindingInput{
		ResourceType: string(roleBindingInput.ResourceType),
		Role:         roleBindingInput.Role,
		ResourceId:   roleBindingInput.ResourceId,
	}
}

func toServiceAccount(serviceAccount admin.ServiceAccount) *ServiceAccount {
	return &ServiceAccount{
		Id:        serviceAccount.Id.String(),
		Name:      serviceAccount.Name,
		ClientId:  serviceAccount.ClientId,
		CreatedAt: serviceAccount.CreatedAt,
		UpdatedAt: serviceAccount.UpdatedAt,
	}
}

func toServiceAccountWithSecret(serviceAccount admin.ServiceAccountWithSecret) *ServiceAccountWithSecret {
	return &ServiceAccountWithSecret{
		ServiceAccount: *toServiceAccount(serviceAccount.ServiceAccount),
		ClientSecret:   serviceAccount.ClientSecret,
	}
}

func toServiceAccountList(serviceAccountList admin.ServiceAccountList) *ServiceAccountList {
	list := &ServiceAccountList{
		Data: make([]*ServiceAccount, len(serviceAccountList.Data)),
	}
	for i, serviceAccount := range serviceAccountList.Data {
		list.Data[i] = toServiceAccount(serviceAccount)
	}
	if serviceAccountList.Pagination != nil {
		list.Pagination = paginationFromNext(derefOrDefault(serviceAccountList.Pagination.Next, ""))
	}
	return list
}

func toInvite(invite admin.Invite) *Invite {
	return &Invite{
		Id:          invite.Id.String(),
		Email:       string(invite.Email),
		Status:      InviteStatus(invite.Status),
		CreatedAt:   invite.CreatedAt,
		ExpiresAt:   invite.ExpiresAt,
		ProcessedAt: invite.ProcessedAt,
	}
}

func toInviteList(inviteList admin.InviteList) *InviteList {
	list := &InviteList{
		Data: make([]*Invite, len(inviteList.Data)),
	}
	for i, invite := range inviteList.Data {
		list.Data[i] = toInvite(invite)
	}
	if inviteList.Pagination != nil {
		list.Pagination = paginationFromNext(derefOrDefault(inviteList.Pagination.Next, ""))
	}
	return list
}

func toUser(user admin.User) *User {
	var accounts *[]UserAccount
	if user.Accounts != nil {
		list := make([]UserAccount, len(*user.Accounts))
		for i, account := range *user.Accounts {
			list[i] = UserAccount{Type: account.Type, NameId: account.NameId}
		}
		accounts = &list
	}
	return &User{
		Id:       user.Id.String(),
		Email:    string(user.Email),
		Name:     user.Name,
		Accounts: accounts,
	}
}

func toUserList(userList admin.UserList) *UserList {
	list := &UserList{
		Data: make([]*User, len(userList.Data)),
	}
	for i, user := range userList.Data {
		list.Data[i] = toUser(user)
	}
	if userList.Pagination != nil {
		list.Pagination = paginationFromNext(derefOrDefault(userList.Pagination.Next, ""))
	}
	return list
}
