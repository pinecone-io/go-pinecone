//go:build integration

package pinecone

import (
	"context"
	"fmt"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (ts *integrationTests) TestNamespaceAliases() {
	if ts.indexType != "serverless" {
		ts.T().Skip("Namespace aliases are only supported in serverless indexes")
	}
	t := ts.T()
	ctx := context.Background()
	suffix := generateTestIndexName()
	blueNs, greenNs, aliasName := "alias-blue-"+suffix, "alias-green-"+suffix, "alias-"+suffix

	blue := ts.idxConn.WithNamespace(blueNs)
	green := ts.idxConn.WithNamespace(greenNs)
	_, err := blue.UpsertVectors(ctx, []*Vector{{Id: "blue-1", Values: generateVectorValues(*ts.dimension)}})
	require.NoError(t, err)
	_, err = green.UpsertVectors(ctx, []*Vector{{Id: "green-1", Values: generateVectorValues(*ts.dimension)}})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = ts.idxConn.NamespaceAliases.Delete(ctx, aliasName)
		_ = ts.idxConn.DeleteNamespace(ctx, blueNs)
		_ = ts.idxConn.DeleteNamespace(ctx, greenNs)
	})

	for conn, id := range map[*IndexConnection]string{blue: "blue-1", green: "green-1"} {
		retryAssertionsWithDefaults(t, func() error {
			res, err := conn.FetchVectors(ctx, []string{id})
			if err != nil {
				return err
			}
			if _, ok := res.Vectors[id]; !ok {
				return fmt.Errorf("vector %s not yet readable", id)
			}
			return nil
		})
	}

	created, err := ts.idxConn.NamespaceAliases.Create(ctx, &CreateNamespaceAliasParams{Name: aliasName, TargetNamespace: blueNs})
	if status.Code(err) == codes.Unimplemented {
		t.Skip("namespace aliases are not enabled for the test index")
	}
	require.NoError(t, err)
	assert.Equal(t, aliasName, created.Name)
	assert.Equal(t, blueNs, created.TargetNamespace)
	assert.False(t, created.CreatedAt.IsZero())
	assert.Equal(t, created.CreatedAt, created.UpdatedAt)

	viaAlias := ts.idxConn.WithNamespace(aliasName)
	res, err := viaAlias.FetchVectors(ctx, []string{"blue-1"})
	require.NoError(t, err)
	assert.Contains(t, res.Vectors, "blue-1")
	assert.Equal(t, blueNs, res.Namespace, "a read through the alias reports the target namespace")

	_, err = ts.idxConn.NamespaceAliases.Create(ctx, &CreateNamespaceAliasParams{Name: aliasName, TargetNamespace: blueNs})
	assert.Equal(t, codes.AlreadyExists, status.Code(err))
	info, ok := ErrorInfoFrom(err)
	require.True(t, ok, "the conflict names a reason: %v", err)
	assert.Equal(t, ReasonAliasAlreadyExists, info.Reason)
	assert.Equal(t, blueNs, info.Metadata["target_namespace"])

	updated, err := ts.idxConn.NamespaceAliases.Update(ctx, aliasName, &UpdateNamespaceAliasParams{TargetNamespace: greenNs})
	require.NoError(t, err)
	assert.Equal(t, greenNs, updated.TargetNamespace)
	assert.True(t, updated.UpdatedAt.After(created.UpdatedAt))

	res, err = viaAlias.FetchVectors(ctx, []string{"green-1"})
	require.NoError(t, err, "reads after Update returns are served by the new target, with no polling")
	assert.Contains(t, res.Vectors, "green-1")
	assert.Equal(t, greenNs, res.Namespace)

	described, err := ts.idxConn.NamespaceAliases.Describe(ctx, aliasName)
	require.NoError(t, err)
	assert.Equal(t, greenNs, described.TargetNamespace)

	page, err := ts.idxConn.NamespaceAliases.List(ctx, &ListNamespaceAliasesParams{TargetNamespace: &greenNs})
	require.NoError(t, err)
	require.Len(t, page.NamespaceAliases, 1)
	assert.Equal(t, aliasName, page.NamespaceAliases[0].Name)
	assert.Equal(t, int32(1), page.TotalCount)

	_, err = viaAlias.UpsertVectors(ctx, []*Vector{{Id: "via-alias", Values: generateVectorValues(*ts.dimension)}})
	require.Error(t, err, "writes through an alias are rejected")
	info, ok = ErrorInfoFrom(err)
	require.True(t, ok, "the rejected write names a reason: %v", err)
	assert.Contains(t, []string{ReasonWriteToAlias, ReasonNameInUseByAlias}, info.Reason)

	err = ts.idxConn.DeleteNamespace(ctx, greenNs)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	info, ok = ErrorInfoFrom(err)
	require.True(t, ok, "the blocked delete names a reason: %v", err)
	assert.Equal(t, ReasonNamespaceTargetedByAlias, info.Reason)

	require.NoError(t, ts.idxConn.NamespaceAliases.Delete(ctx, aliasName))
	_, err = ts.idxConn.NamespaceAliases.Describe(ctx, aliasName)
	assert.Equal(t, codes.NotFound, status.Code(err))
	require.NoError(t, ts.idxConn.DeleteNamespace(ctx, greenNs), "the namespace can be deleted once no alias points to it")
}
