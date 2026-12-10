package meta

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"adfile.dev/adfile"
	"github.com/google/go-cmp/cmp"
)

func TestSchema(t *testing.T) {
	schema := new(Platform).Schema()
	if err := schema.Check(); err != nil {
		t.Fatal(err)
	}
}

// TestAmount holds that an amount of the configuration is what the API
// counts of the currency's least unit, and back.
func TestAmount(t *testing.T) {
	for _, test := range []struct {
		name     string
		currency string
		amount   string
		exp      int64
		expErr   bool
	}{
		{
			name:     "a hundredth is the least of a dollar",
			currency: "USD",
			amount:   "2.5",
			exp:      250,
		},
		{
			name:     "a whole amount",
			currency: "EUR",
			amount:   "50",
			exp:      5000,
		},
		{
			name:     "a yen has nothing less",
			currency: "JPY",
			amount:   "500",
			exp:      500,
		},
		{
			name:     "a part of a yen is none",
			currency: "JPY",
			amount:   "500.5",
			expErr:   true,
		},
		{
			name:     "less than a hundredth is none",
			currency: "USD",
			amount:   "0.005",
			expErr:   true,
		},
		{
			name:     "a word is no amount",
			currency: "USD",
			amount:   "much",
			expErr:   true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			unit := offset(test.currency)
			act, err := parseAmount(test.amount, unit)
			if (err != nil) != test.expErr {
				t.Fatalf("error: %v; want one: %t", err, test.expErr)
			}
			if err != nil {
				return
			}
			if act != test.exp {
				t.Errorf("least units: %d; want %d", act, test.exp)
			}
			if act := decimal(act, unit); act != test.amount {
				t.Errorf("written again: %q; want %q", act, test.amount)
			}
		})
	}
}

// TestErrors holds that what Meta says of a request it refused is said,
// and that a request that could not be made is said without its URL,
// which has the token.
func TestErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		closed bool
		exp    string
	}{
		{
			name:   "what is written for a person",
			status: http.StatusBadRequest,
			body: `{"error": {"message": "Invalid parameter", "code": 100,` +
				` "error_subcode": 1885183, "error_user_title": "App in development",` +
				` "error_user_msg": "Publish the app first."}}`,
			exp: "meta ads: list ad accounts: App in development: Publish the app first. (code 100, subcode 1885183)",
		},
		{
			name:   "the message where nothing is",
			status: http.StatusUnauthorized,
			body:   `{"error": {"message": "Invalid OAuth access token.", "code": 190}}`,
			exp:    "meta ads: list ad accounts: Invalid OAuth access token. (code 190)",
		},
		{
			name:   "a server that is not there",
			closed: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				w.Write([]byte(test.body))
			}))
			if test.closed {
				api.Close()
			} else {
				defer api.Close()
			}
			p := &Platform{
				AccessToken: "s3cret-token",
				Endpoint:    api.URL,
			}
			_, err := p.Accounts(t.Context())
			if err == nil {
				t.Fatal("no error; want one")
			}
			if strings.Contains(err.Error(), "s3cret-token") {
				t.Errorf("the error has the token: %v", err)
			}
			if test.exp != "" && err.Error() != test.exp {
				t.Errorf("error: %q; want %q", err, test.exp)
			}
		})
	}
}

// TestNarrow holds that what Meta does not change or take away is said
// and not sent.
func TestNarrow(t *testing.T) {
	c := adfile.Change{
		Action: adfile.ActionUpdate,
		Kind:   adfile.KindGroup,
		Path:   "launch/builders",
		ID:     "g1",
		Fields: []adfile.FieldChange{
			{
				Name: "name",
				To:   "Builders",
			},
			{
				Name: "budget",
				From: "20/day",
			},
			{
				Name: "end_time",
				From: "2027-01-01T00:00:00Z",
			},
		},
	}
	narrowed, ok, left := new(Platform).Narrow(c)
	if !ok {
		t.Fatal("nothing of the change is made")
	}
	var act []string
	for _, f := range narrowed.Fields {
		act = append(act, f.Name)
	}
	if exp := []string{"name", "end_time"}; !cmp.Equal(exp, act) {
		t.Errorf(
			"fields: %s",
			cmp.Diff(exp, act),
		)
	}
	exp := []string{
		"budget (the account has one, and Meta does not say how it is unset: write it)",
	}
	if !cmp.Equal(exp, left) {
		t.Errorf(
			"left: %s",
			cmp.Diff(exp, left),
		)
	}
}
