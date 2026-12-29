package store

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type ContactNameStore interface {
	// ContactNames returns the known name for each normalized phone number.
	ContactNames(ctx context.Context, phones []string) (map[string]string, error)
}

// KnownContactName returns a cleaned person's or company's name, or "" when
// the value is empty or only a placeholder.
func KnownContactName(name string) string {
	n := strings.Join(strings.Fields(name), " ")
	if n == "" || strings.Contains(n, "@") {
		return ""
	}
	low := strings.ToLower(n)
	switch low {
	case "signing.co.za user", "unknown", "unknown client", "unnamed", "no name", "needs name", "client", "n/a":
		return ""
	}
	if strings.HasPrefix(low, "client ") {
		allDigits := true
		for _, r := range strings.TrimSpace(low[len("client "):]) {
			if !unicode.IsDigit(r) {
				allDigits = false
			}
		}
		if allDigits {
			return ""
		}
	}
	for _, r := range n {
		if unicode.IsLetter(r) {
			return n
		}
	}
	return ""
}

type contactNameData struct {
	users    []User
	members  []Member
	clients  []Client
	packages []Package
}

type nameCandidate struct {
	name     string
	priority int
	at       time.Time
}

func (d contactNameData) resolve(phones []string) map[string]string {
	want := map[string]bool{}
	best := map[string]nameCandidate{}
	for _, p := range phones {
		if n := NormalizeSignerPhone(p); n != "" {
			want[n] = true
		}
	}
	add := func(phone, name string, priority int, at time.Time) {
		p := NormalizeSignerPhone(phone)
		name = KnownContactName(name)
		if p == "" || !want[p] || name == "" {
			return
		}
		old, ok := best[p]
		if !ok || priority < old.priority ||
			(priority == old.priority && at.After(old.at)) ||
			(priority == old.priority && at.Equal(old.at) && name < old.name) {
			best[p] = nameCandidate{name: name, priority: priority, at: at}
		}
	}
	users := map[string]User{}
	for _, u := range d.users {
		users[u.ID] = u
		priority := 2
		if u.PhoneVerified {
			priority = 1
		}
		add(u.Phone, u.FullName, priority, u.UpdatedAt)
	}
	for _, m := range d.members {
		if m.Status != MemberActive {
			continue
		}
		if u, ok := users[m.UserID]; ok {
			add(u.Phone, m.Name, 3, m.UpdatedAt)
		}
	}
	clients := append([]Client(nil), d.clients...)
	sort.SliceStable(clients, func(i, j int) bool { return clients[i].ID < clients[j].ID })
	for _, c := range clients {
		if c.RemovedAt != nil || c.MergedIntoID != "" || c.Status == "removed" {
			continue
		}
		matchedContact := map[string]bool{}
		for _, cc := range c.Contacts {
			if KnownContactName(cc.Name) != "" {
				add(cc.Phone, cc.Name, 4, c.UpdatedAt)
				matchedContact[NormalizeSignerPhone(cc.Phone)] = true
			}
		}
		p := c.Phone
		if p == "" {
			p = c.PhoneNormalized
		}
		if !matchedContact[NormalizeSignerPhone(p)] {
			name := c.DisplayName
			if c.NeedsName {
				name = ""
			}
			if KnownContactName(name) == "" {
				name = c.CompanyName
			}
			add(p, name, 5, c.UpdatedAt)
		}
	}
	for _, p := range d.packages {
		if p.DeletedAt != nil {
			continue
		}
		for _, c := range p.EffectiveClients() {
			add(c.Phone, c.Name, 6, p.UpdatedAt)
		}
	}
	out := map[string]string{}
	for p, c := range best {
		out[p] = c.name
	}
	return out
}

func (d *Dynamo) ContactNames(ctx context.Context, phones []string) (map[string]string, error) {
	var data contactNameData
	if len(phones) == 0 {
		return map[string]string{}, nil
	}
	var start map[string]types.AttributeValue
	for {
		out, err := d.client.Scan(ctx, &dynamodb.ScanInput{
			TableName:                aws.String(d.table),
			ExclusiveStartKey:        start,
			FilterExpression:         aws.String("#t IN (:user, :member, :client, :package)"),
			ExpressionAttributeNames: map[string]string{"#t": "Type"},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":user":    &types.AttributeValueMemberS{Value: "user"},
				":member":  &types.AttributeValueMemberS{Value: "member"},
				":client":  &types.AttributeValueMemberS{Value: "client"},
				":package": &types.AttributeValueMemberS{Value: "package"},
			},
		})
		if err != nil {
			return nil, err
		}
		var items []item
		if err := attributevalue.UnmarshalListOfMaps(out.Items, &items); err != nil {
			return nil, err
		}
		for _, it := range items {
			raw := it.Data
			if isPackedLargeData(raw) {
				continue
			}
			switch it.Type {
			case "user":
				if strings.HasPrefix(it.PK, "USER#") && it.SK == "PROFILE" {
					var u User
					if json.Unmarshal([]byte(raw), &u) == nil {
						data.users = append(data.users, u)
					}
				}
			case "member":
				var m Member
				if json.Unmarshal([]byte(raw), &m) == nil {
					data.members = append(data.members, m)
				}
			case "client":
				var c Client
				if json.Unmarshal([]byte(raw), &c) == nil {
					data.clients = append(data.clients, c)
				}
			case "package":
				if strings.HasPrefix(it.PK, "BIZ#") && strings.HasPrefix(it.SK, "PKG#") {
					var p Package
					if json.Unmarshal([]byte(raw), &p) == nil {
						data.packages = append(data.packages, p)
					}
				}
			}
		}
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		// A verified account is the highest priority, but continue to give
		// consistent results across pages.
		start = out.LastEvaluatedKey
	}
	return data.resolve(phones), nil
}

func (m *Memory) ContactNames(_ context.Context, phones []string) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var d contactNameData
	for _, u := range m.users {
		d.users = append(d.users, u)
	}
	for _, v := range m.members {
		d.members = append(d.members, v)
	}
	for _, c := range m.clients {
		d.clients = append(d.clients, c)
	}
	for _, p := range m.packages {
		d.packages = append(d.packages, p)
	}
	return d.resolve(phones), nil
}
