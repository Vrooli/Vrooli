package jobs

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttptest"
)

func TestATSReadsOnlyListedEmployerJobsAndKeepsQueriesLocal(t *testing.T) {
	client := &apihttptest.FakeDoer{}
	client.AddResponse(200, []byte(`{"jobs":[
		{"title":"Product Engineer","location":"Remote","isListed":true,"jobUrl":"https://jobs.ashbyhq.com/acme/active","applyUrl":"https://jobs.ashbyhq.com/acme/active/application"},
		{"title":"Product Engineer","isListed":false,"jobUrl":"https://jobs.ashbyhq.com/acme/unlisted","applyUrl":"https://jobs.ashbyhq.com/acme/unlisted/application"},
		{"title":"Support Associate","isListed":true,"jobUrl":"https://jobs.ashbyhq.com/acme/other","applyUrl":"https://jobs.ashbyhq.com/acme/other/application"}
	]}`))
	providers, err := ATSProviders(`[{"provider":"ashby","board":"Acme Team","company":"Acme"}]`, client)
	require.NoError(t, err)
	require.Len(t, providers, 1)
	rows, err := providers[0].Search(context.Background(), "product engineer")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "active", rows[0].SourceID)
	require.Equal(t, "Acme", rows[0].Company)
	require.Equal(t, "https://api.ashbyhq.com/posting-api/job-board/Acme%20Team", client.Requests[0].URL.String())
	require.Empty(t, client.Requests[0].Header.Get("Authorization"))
}

func TestATSRejectsArbitraryEndpointsAndDuplicateBoards(t *testing.T) {
	for _, raw := range []string{
		`[{"provider":"ashby","board":"https://elsewhere.invalid","company":"Acme"}]`,
		`[{"provider":"ashby","board":"acme","company":"Acme"},{"provider":"ashby","board":"ACME","company":"Other"}]`,
	} {
		_, err := ATSProviders(raw, &apihttptest.FakeDoer{})
		require.Error(t, err)
	}
}

func TestATSParsesGreenhouseAndLever(t *testing.T) {
	client := &apihttptest.FakeDoer{}
	client.AddResponse(200, []byte(`{"jobs":[{"id":7,"title":"Engineer","location":{"name":"Remote"},"absolute_url":"https://job-boards.greenhouse.io/acme/jobs/7"}]}`))
	client.AddResponse(200, []byte(`[{"id":"8","text":"Engineer","categories":{"location":"Remote"},"hostedUrl":"https://jobs.lever.co/beta/8","applyUrl":"https://jobs.lever.co/beta/8/apply","descriptionPlain":"Build APIs"}]`))
	providers, err := ATSProviders(`[{"provider":"greenhouse","board":"acme","company":"Acme"},{"provider":"lever","board":"beta","company":"Beta"}]`, client)
	require.NoError(t, err)
	for _, provider := range providers {
		rows, err := provider.Search(context.Background(), "engineer remote")
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, "Remote", rows[0].Location)
		require.Equal(t, "found", rows[0].Status)
	}
}
