//go:build e2e

package fakeshops

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/Marcowich0/Shopcom/internal/parcel"
)

// field is a line such as "Tracking number: 123" in a mail.
var field = regexp.MustCompile(`(?m)^([A-Z][a-z ]+): (.+)$`)

var linkNumber = regexp.MustCompile(`\[link (\d+):`)

// subjects tells the status from what the subject says. The first that fits counts.
var subjects = []struct {
	says   string
	status parcel.Status
}{
	{"confirm", parcel.Ordered}, {"delivered", parcel.Delivered}, {"ready", parcel.Ready}, {"today", parcel.OutToday},
	{"delayed", parcel.Problem}, {"on its way", parcel.Shipped},
}

// mailReader understands mails with one field on each line, and nothing else. The names
// of the fields are below.
func mailReader(key func() string) parcel.Reader {
	return func(ctx context.Context, q parcel.Question) (parcel.Answer, error) {
		if key() == "" {
			return parcel.Answer{}, parcel.ErrNeedsKey
		}
		if err := wait(ctx, readTime); err != nil {
			return parcel.Answer{}, err
		}
		f := map[string]string{}
		for _, m := range field.FindAllStringSubmatch(q.Mail.Text, -1) {
			f[m[1]] = m[2]
		}
		u := parcel.Update{
			Shop: f["Shop"], Contents: f["Contents"], OrderNumber: f["Order number"], Carrier: f["Carrier"], TrackingNumber: f["Tracking number"],
			Event: f["News"], Place: f["Place"], ExpectedFrom: f["Expected"], PickupPlace: f["Pick up at"], PickupCode: f["Code"], PickupBy: f["Before"],
		}
		for _, s := range subjects {
			if strings.Contains(strings.ToLower(q.Mail.Subject), s.says) {
				u.Status = s.status
				break
			}
		}
		if u.Status == "" || u.OrderNumber == "" && u.TrackingNumber == "" {
			return parcel.Answer{Summary: "This mail is not about a parcel."}, nil
		}
		if m := linkNumber.FindStringSubmatch(q.Mail.Text); m != nil {
			u.TrackingLink, _ = strconv.Atoi(m[1])
		}
		for _, p := range q.Purchases {
			if strings.EqualFold(p.Shop, u.Shop) {
				u.PurchaseID = p.ID
			}
		}
		return parcel.Answer{Summary: q.Mail.Subject + ".", Updates: []parcel.Update{u}}, nil
	}
}
