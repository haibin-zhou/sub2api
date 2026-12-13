export default {
  expiring: {
    title: 'Expiring Subscriptions',
    description: 'Subscriptions expiring within 7 days (soonest first), plus upstream account and revenue overview',
    cards: {
      accounts: 'Enterprise Accounts',
      accountsDetail: 'Active {active} · Error {error} · Disabled {disabled}',
      idle: 'Idle Accounts (7d)',
      idleDetail: '{ratio} of total (no calls in 7 days)',
      expiringSoon: 'Expiring in 7 Days',
      expiringSoonDetail: 'Subscriptions to follow up for renewal',
      payingUsers: 'Paying Users',
      payingUsersDetail: '{count} paid orders',
      revenue: 'Total Revenue',
      revenueDetail: 'Net of refunds, per currency',
    },
    table: {
      user: 'User',
      group: 'Group',
      startsAt: 'Starts At',
      expiresAt: 'Expires At',
      remaining: 'Remaining',
      weeklyUsage: 'Weekly Usage',
    },
    remaining: {
      daysHours: '{days}d {hours}h',
      hours: '{hours}h',
      minutes: '{minutes}m',
    },
    empty: 'No subscriptions expiring in the next 7 days',
    loadFailed: 'Failed to load expiring subscriptions',
  },
}
