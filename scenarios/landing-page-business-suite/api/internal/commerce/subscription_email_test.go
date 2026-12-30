package commerce

import "testing"

func TestSubscriptionSnapshotEmail(t *testing.T) {
	db, _ := newCommercePostgres(t)
	repo := NewStripeRepository(db)
	ctx := t.Context()
	const original = "buyer@example.invalid"
	for _, path := range []string{"refresh", "upsert"} {
		for _, tc := range []struct{ name, customer, account, email, want string }{
			{"omitted", "cus_1", "", "", original},
			{"same", "cus_1", "acct_1", "", original},
			{"changed-email", "cus_1", "acct_1", "new@example.invalid", "new@example.invalid"},
			{"changed-customer", "cus_2", "acct_1", "", ""},
			{"changed-account", "cus_1", "acct_2", "", ""},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				id := "sub_" + path + "_" + tc.name
				rec := SubscriptionRecord{SubscriptionID: id, CustomerID: "cus_1", CustomerEmail: original, BusinessAccountID: "acct_1", Status: "active", BillingCycleStart: 1}
				if err := repo.UpsertSubscriptionContext(ctx, &rec); err != nil {
					t.Fatal(err)
				}
				rec.CustomerID, rec.BusinessAccountID, rec.CustomerEmail = tc.customer, tc.account, tc.email
				if path == "refresh" {
					revision, err := repo.linkedSubscriptionRevision(ctx, id)
					if err != nil {
						t.Fatal(err)
					}
					if err := repo.updateSubscriptionAtRevision(ctx, &rec, revision); err != nil {
						t.Fatal(err)
					}
				} else if err := repo.UpsertSubscriptionContext(ctx, &rec); err != nil {
					t.Fatal(err)
				}
				var email string
				if err := db.QueryRowContext(ctx, "SELECT customer_email FROM subscriptions WHERE subscription_id=$1", id).Scan(&email); err != nil {
					t.Fatal(err)
				}
				if email != tc.want {
					t.Fatalf("email=%q want %q", email, tc.want)
				}
			})
		}
	}
}
