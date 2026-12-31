package configuration

// Environment variables that set or override configuration.
const (
	EnvEnvFile          = "AGM_ENV_FILE"
	EnvConfig           = "AGM_CONFIG"
	EnvTransport        = "AGM_TRANSPORT"
	EnvHTTPAddr         = "AGM_HTTP_ADDR"
	EnvLogLevel         = "AGM_LOG_LEVEL"
	EnvReadOnly         = "AGM_READ_ONLY"
	EnvAllowDestructive = "AGM_ALLOW_DESTRUCTIVE"
	EnvAllowComments    = "AGM_ALLOW_COMMENTS"
	EnvAllowRepos       = "AGM_ALLOW_REPOS"
	EnvProvider         = "AGM_PROVIDER"

	EnvBitbucketBaseURL     = "BITBUCKET_BASE_URL"
	EnvBitbucketAuthType    = "BITBUCKET_AUTH_TYPE"
	EnvBitbucketWorkspace   = "BITBUCKET_WORKSPACE"
	EnvBitbucketEmail       = "BITBUCKET_EMAIL"
	EnvBitbucketAPIToken    = "BITBUCKET_API_TOKEN"
	EnvBitbucketAccessToken = "BITBUCKET_ACCESS_TOKEN"

	EnvBitbucketOAuthClientID     = "BITBUCKET_OAUTH_CLIENT_ID"
	EnvBitbucketOAuthClientSecret = "BITBUCKET_OAUTH_CLIENT_SECRET"

	EnvAzureDevOpsBaseURL       = "AZURE_DEVOPS_BASE_URL"
	EnvAzureDevOpsAuthType      = "AZURE_DEVOPS_AUTH_TYPE"
	EnvAzureDevOpsOrganizations = "AZURE_DEVOPS_ORGANIZATIONS"
	EnvAzureDevOpsProject       = "AZURE_DEVOPS_PROJECT"
	EnvAzureDevOpsPAT           = "AZURE_DEVOPS_PAT"

	EnvEntraTenantID      = "ENTRA_TENANT_ID"
	EnvEntraApplicationID = "ENTRA_APPLICATION_ID"
	EnvEntraClientSecret  = "ENTRA_CLIENT_SECRET"
)
