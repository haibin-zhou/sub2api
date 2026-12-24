package adminaccess

import "testing"

func TestScopedPermissionCatalogRequiresExplicitGrant(t *testing.T) {
	for _, id := range []string{"accounts.identity.read", "accounts.usage.read", "accounts.options.write", "accounts.rate.write", "groups.list.read", "groups.capacity.read", "openai.tokens.refresh"} {
		found := false
		for _, entry := range PermissionCatalog() {
			if entry.ID == id {
				found = true
			}
		}
		if !found {
			t.Errorf("权限未登记: %s", id)
		}
	}
	if RouteAllowed(Policy{}, "POST", "/api/v1/admin/openai/refresh-token") {
		t.Fatal("旧策略不得继承新增权限")
	}
}

// 渠道分销接口不登记任何权限：即使受限密钥拥有全部全局权限也不可访问。
func TestDistributionRoutesDeniedForScopedKeys(t *testing.T) {
	policy := Policy{}
	for _, entry := range PermissionCatalog() {
		if entry.Scope == "global" {
			policy.GlobalPermissions = append(policy.GlobalPermissions, entry.ID)
		}
	}
	for _, route := range [][2]string{
		{"GET", "/api/v1/admin/distribution/distributors"},
		{"PUT", "/api/v1/admin/distribution/distributors/:id/status"},
		{"POST", "/api/v1/admin/distribution/statements/:id/confirm"},
		{"POST", "/api/v1/admin/distribution/statements/confirm-batch"},
		{"GET", "/api/v1/admin/distribution/statements/export"},
		{"PUT", "/api/v1/admin/distribution/settings"},
		{"POST", "/api/v1/admin/distribution/settlement/run"},
	} {
		if RouteAllowed(policy, route[0], route[1]) {
			t.Errorf("受限密钥不得访问 %s %s", route[0], route[1])
		}
	}
}

// 邀请裂变接口同样不登记任何权限：受限密钥一律拒绝。
func TestReferralRoutesDeniedForScopedKeys(t *testing.T) {
	policy := Policy{}
	for _, entry := range PermissionCatalog() {
		if entry.Scope == "global" {
			policy.GlobalPermissions = append(policy.GlobalPermissions, entry.ID)
		}
	}
	for _, route := range [][2]string{
		{"GET", "/api/v1/admin/referral/rewards"},
		{"POST", "/api/v1/admin/referral/rewards/:id/void"},
		{"GET", "/api/v1/admin/referral/coupons"},
		{"POST", "/api/v1/admin/referral/coupons/:id/void"},
		{"GET", "/api/v1/admin/referral/settings"},
		{"PUT", "/api/v1/admin/referral/settings"},
	} {
		if RouteAllowed(policy, route[0], route[1]) {
			t.Errorf("受限密钥不得访问 %s %s", route[0], route[1])
		}
	}
}

func TestSeatPoolRoutesDeniedForScopedKeys(t *testing.T) {
	ids := []string{}
	for _, definition := range definitions {
		if definition.Scope == "global" {
			ids = append(ids, definition.ID)
		}
	}
	for _, route := range [][2]string{
		{"GET", "/api/v1/admin/subscriptions/ops/seat-pool"},
		{"GET", "/api/v1/admin/subscriptions/ops/seat-pool/accounts"},
		{"PUT", "/api/v1/admin/subscriptions/ops/seat-pool/mode"},
		{"PUT", "/api/v1/admin/subscriptions/ops/seat-pool/provision"},
		{"POST", "/api/v1/admin/subscriptions/ops/seat-pool/accounts/:id"},
	} {
		if RouteAllowed(Policy{GlobalPermissions: ids}, route[0], route[1]) {
			t.Fatalf("scoped key must not reach %s %s", route[0], route[1])
		}
	}
}
