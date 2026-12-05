//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type seatGroupRepo struct {
	GroupRepository
	groups map[int64]*Group
}

func (r *seatGroupRepo) GetByID(_ context.Context, id int64) (*Group, error) {
	if g, ok := r.groups[id]; ok {
		return g, nil
	}
	return nil, ErrGroupNotFound
}

type seatSubRepo struct {
	UserSubscriptionRepository
	subs []UserSubscription
}

func (r *seatSubRepo) GetByID(_ context.Context, id int64) (*UserSubscription, error) {
	for i := range r.subs {
		if r.subs[i].ID == id && r.subs[i].DeletedAt == nil {
			s := r.subs[i]
			return &s, nil
		}
	}
	return nil, ErrSubscriptionNotFound
}

func (r *seatSubRepo) ListByUserID(_ context.Context, userID int64) ([]UserSubscription, error) {
	var out []UserSubscription
	for _, s := range r.subs {
		if s.UserID == userID && s.DeletedAt == nil {
			out = append(out, s)
		}
	}
	return out, nil
}

func seatGroup(id int64, name, status string) *Group {
	return &Group{ID: id, Name: name, Status: status, SubscriptionType: SubscriptionTypeSubscription}
}

// 占位分组 5 Standard / 6 Premium；专属分组 11 Standard:alice、12 Premium:alice、13 Standard:bob、14 Standard:alice2（停用）
func newSeatRenewalService(subs ...UserSubscription) *PaymentService {
	active := payment.EntityStatusActive
	groups := map[int64]*Group{
		5:  seatGroup(5, "Standard", active),
		6:  seatGroup(6, "Premium", active),
		11: seatGroup(11, "Standard:alice@x.com", active),
		12: seatGroup(12, "Premium:alice@x.com", active),
		13: seatGroup(13, "Standard:bob@x.com", active),
		14: seatGroup(14, "Standard:alice2@x.com", "disabled"),
		15: seatGroup(15, "Standardized", active),
	}
	return &PaymentService{
		groupRepo:       &seatGroupRepo{groups: groups},
		subscriptionSvc: &SubscriptionService{userSubRepo: &seatSubRepo{subs: subs}},
	}
}

var standardPlan = &dbent.SubscriptionPlan{ID: 1, GroupID: 5, Name: "Standard"}

func seatSub(id, userID, groupID int64) UserSubscription {
	return UserSubscription{ID: id, UserID: userID, GroupID: groupID, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(24 * time.Hour)}
}

func requireSeatReason(t *testing.T, err error, reason string) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, reason, infraerrors.Reason(err))
}

func TestIsSeatGroupOfPlanGroup(t *testing.T) {
	require.True(t, isSeatGroupOfPlanGroup("Standard:alice@x.com", "Standard"))
	require.True(t, isSeatGroupOfPlanGroup(" Standard:a ", " Standard "))
	require.False(t, isSeatGroupOfPlanGroup("Standard:", "Standard"))
	require.False(t, isSeatGroupOfPlanGroup("Standard", "Standard"))
	require.False(t, isSeatGroupOfPlanGroup("Standardized", "Standard"))
	require.False(t, isSeatGroupOfPlanGroup("Premium:alice@x.com", "Standard"))
	require.False(t, isSeatGroupOfPlanGroup("standard:alice@x.com", "Standard"))
	require.False(t, isSeatGroupOfPlanGroup("x", ""))
}

func TestResolveExplicitRenewOwnSeat(t *testing.T) {
	svc := newSeatRenewalService(seatSub(101, 1, 11))
	gid, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 101)
	require.NoError(t, err)
	require.Equal(t, int64(11), gid)
}

func TestResolveExplicitRenewExpiredSeat(t *testing.T) {
	expired := seatSub(101, 1, 11)
	expired.Status = SubscriptionStatusExpired
	expired.ExpiresAt = time.Now().Add(-48 * time.Hour)
	svc := newSeatRenewalService(expired)
	gid, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 101)
	require.NoError(t, err)
	require.Equal(t, int64(11), gid)
}

func TestResolveExplicitRenewRejectsOthersSubscription(t *testing.T) {
	svc := newSeatRenewalService(seatSub(103, 2, 13))
	_, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 103)
	requireSeatReason(t, err, "RENEW_SUBSCRIPTION_NOT_FOUND")
}

func TestResolveExplicitRenewRejectsRevoked(t *testing.T) {
	revoked := seatSub(101, 1, 11)
	now := time.Now()
	revoked.DeletedAt = &now
	svc := newSeatRenewalService(revoked)
	_, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 101)
	requireSeatReason(t, err, "RENEW_SUBSCRIPTION_NOT_FOUND")
}

func TestResolveExplicitRenewRejectsTierMismatch(t *testing.T) {
	svc := newSeatRenewalService(seatSub(102, 1, 12))
	_, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 102)
	requireSeatReason(t, err, "RENEW_TIER_MISMATCH")
}

func TestResolveExplicitRenewRejectsDisabledSeatGroup(t *testing.T) {
	svc := newSeatRenewalService(seatSub(104, 1, 14))
	_, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 104)
	requireSeatReason(t, err, "RENEW_GROUP_UNAVAILABLE")
}

func TestResolveExplicitRenewPlanGroupItself(t *testing.T) {
	svc := newSeatRenewalService(seatSub(105, 1, 5))
	gid, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 105)
	require.NoError(t, err)
	require.Equal(t, int64(5), gid)
}

func TestResolveAutoSingleSeat(t *testing.T) {
	// 同档位唯一可用席位 → 自动续；Premium 席位、停用席位、名称相似分组不计入
	svc := newSeatRenewalService(seatSub(101, 1, 11), seatSub(102, 1, 12), seatSub(104, 1, 14), seatSub(106, 1, 15))
	gid, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 0)
	require.NoError(t, err)
	require.Equal(t, int64(11), gid)
}

func TestResolveAutoNoSeatFallsBackToPlanGroup(t *testing.T) {
	svc := newSeatRenewalService(seatSub(102, 1, 12))
	gid, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 0)
	require.NoError(t, err)
	require.Equal(t, int64(5), gid)
}

func TestResolveAutoMultipleSeatsFallsBackToPlanGroup(t *testing.T) {
	svc := newSeatRenewalService(seatSub(101, 1, 11), seatSub(107, 1, 13))
	gid, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 0)
	require.NoError(t, err)
	require.Equal(t, int64(5), gid)
}

func TestResolveAutoIgnoresRevokedSeat(t *testing.T) {
	revoked := seatSub(101, 1, 11)
	now := time.Now()
	revoked.DeletedAt = &now
	svc := newSeatRenewalService(revoked)
	gid, err := svc.resolveSubscriptionTargetGroup(context.Background(), 1, standardPlan, 0)
	require.NoError(t, err)
	require.Equal(t, int64(5), gid)
}
