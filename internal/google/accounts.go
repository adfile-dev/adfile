package google

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"adfile.dev/adfile"
)

const (
	customerQuery = `SELECT customer.id, customer.descriptive_name,` +
		` customer.manager` +
		` FROM customer`

	// clientsQuery selects the accounts under a manager, at any depth, that
	// hold campaigns themselves.
	clientsQuery = `SELECT customer_client.id,` +
		` customer_client.descriptive_name` +
		` FROM customer_client` +
		` WHERE customer_client.status = 'ENABLED'` +
		` AND customer_client.manager = FALSE` +
		` ORDER BY customer_client.id`
)

// Accounts implements [adfile.Platform]. It lists the accounts the user
// was added to and, for each of them that is a manager, the accounts under
// it in its place: a manager holds no campaigns. An account the user was
// added to that cannot be read is listed with the reason.
func (p *Platform) Accounts(ctx context.Context) ([]adfile.PlatformAccount, error) {
	var accessible struct {
		ResourceNames []string `json:"resourceNames"`
	}
	err := p.do(ctx, call{
		Name:   "list accessible customers",
		Method: http.MethodGet,
		Path:   "customers:listAccessibleCustomers",
	}, &accessible)
	if err != nil {
		return nil, err
	}
	var accounts []adfile.PlatformAccount
	for _, resource := range accessible.ResourceNames {
		id, err := constantID(resource)
		if err != nil {
			return nil, err
		}
		customerID := strconv.FormatInt(int64(id), 10)
		found, err := p.accountsOf(ctx, customerID)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			found = []adfile.PlatformAccount{
				{
					ID:      formatCustomerID(customerID),
					Problem: strings.TrimPrefix(err.Error(), "google ads: search: "),
				},
			}
		}
		accounts = append(accounts, found...)
	}
	return accounts, nil
}

// accountsOf is the account with a customer id, or the accounts under it
// when it is a manager.
func (p *Platform) accountsOf(ctx context.Context, customerID string) (accounts []adfile.PlatformAccount, err error) {
	var (
		name    string
		manager bool
	)
	customers := p.search(ctx, searchRequest{
		CustomerID: customerID,
		Query:      customerQuery,
	})
	for r, err := range customers {
		if err != nil {
			return nil, err
		}
		name = r.Customer.DescriptiveName
		manager = r.Customer.Manager
	}
	if !manager {
		return []adfile.PlatformAccount{
			{
				ID:   formatCustomerID(customerID),
				Name: name,
				Settings: adfile.Block{
					"customer_id": customerID,
				},
			},
		}, nil
	}
	clients := p.search(ctx, searchRequest{
		CustomerID:      customerID,
		LoginCustomerID: customerID,
		Query:           clientsQuery,
	})
	for r, err := range clients {
		if err != nil {
			return nil, err
		}
		clientID := strconv.FormatInt(int64(r.CustomerClient.ID), 10)
		accounts = append(accounts, adfile.PlatformAccount{
			ID:   formatCustomerID(clientID),
			Name: r.CustomerClient.DescriptiveName,
			Via: fmt.Sprintf(
				"%s (%s)",
				name, formatCustomerID(customerID),
			),
			Settings: adfile.Block{
				"customer_id":       clientID,
				"login_customer_id": customerID,
			},
		})
	}
	return accounts, nil
}

// formatCustomerID is a customer id as the Google Ads UI shows it:
// 123-456-7890.
func formatCustomerID(id string) string {
	if len(id) != 10 {
		return id
	}
	return id[:3] + "-" + id[3:6] + "-" + id[6:]
}
