import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

const componentPath = resolve(dirname(fileURLToPath(import.meta.url)), '../AppSidebar.vue')
const componentSource = readFileSync(componentPath, 'utf8')
const stylePath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../style.css')
const styleSource = readFileSync(stylePath, 'utf8')

describe('AppSidebar custom SVG styles', () => {
  it('does not override uploaded SVG fill or stroke colors', () => {
    expect(componentSource).toContain('.sidebar-svg-icon {')
    expect(componentSource).toContain('color: currentColor;')
    expect(componentSource).toContain('display: block;')
    expect(componentSource).not.toContain('stroke: currentColor;')
    expect(componentSource).not.toContain('fill: none;')
  })
})

describe('AppSidebar scroll position persistence', () => {
  it('binds a template ref to the sidebar nav element', () => {
    expect(componentSource).toContain('ref="sidebarNavRef"')
    expect(componentSource).toContain('sidebar-nav')
  })

  it('declares sidebarNavRef in script setup', () => {
    expect(componentSource).toContain("const sidebarNavRef = ref<HTMLElement | null>(null)")
  })

  it('saves scroll position on beforeUnmount', () => {
    expect(componentSource).toContain('onBeforeUnmount')
    expect(componentSource).toContain('appStore.sidebarScrollTop')
    expect(componentSource).toContain('sidebarNavRef.value.scrollTop')
  })

  it('restores scroll position on mount', () => {
    expect(componentSource).toContain('onMounted')
    expect(componentSource).toContain('appStore.sidebarScrollTop')
    expect(componentSource).toContain('nextTick')
  })
})

describe('AppSidebar collapsible groups', () => {
  it('lets the user collapse a group even while a child route is active', () => {
    // The expand state must come from the user's override first, falling back
    // to the active-route heuristic only when the user has not clicked yet.
    expect(componentSource).toContain('const groupExpandOverrides = ref<Map<string, boolean>>(new Map())')
    expect(componentSource).not.toContain('expandedGroups.value.has(item.path) || isGroupActive(item)')
  })
})

describe('AppSidebar header styles', () => {
  it('does not clip the version badge dropdown', () => {
    const sidebarHeaderBlockMatch = styleSource.match(/\.sidebar-header\s*\{[\s\S]*?\n {2}\}/)
    const sidebarBrandBlockMatch = componentSource.match(/\.sidebar-brand\s*\{[\s\S]*?\n\}/)

    expect(sidebarHeaderBlockMatch).not.toBeNull()
    expect(sidebarBrandBlockMatch).not.toBeNull()
    expect(sidebarHeaderBlockMatch?.[0]).not.toContain('@apply overflow-hidden;')
    expect(sidebarBrandBlockMatch?.[0]).not.toContain('overflow: hidden;')
  })
})

describe('AppSidebar subscription feature flag', () => {
  it('gates the My Subscriptions entry behind the subscription public-settings flag', () => {
    expect(componentSource).toContain('const flagSubscription = makeSidebarFlag(FeatureFlags.subscription)')
    expect(componentSource).toMatch(/path: '\/subscriptions'[^\n]*featureFlag: flagSubscription/)
  })

  it('also hides the admin Subscription Management entry on recharge-only sites', () => {
    expect(componentSource).toMatch(/path: '\/admin\/subscriptions'[^\n]*featureFlag: flagSubscription/)
  })

  it('derives the purchase entry label from the site billing mode', () => {
    expect(componentSource).toContain("import { resolveSiteBillingMode } from '@/utils/siteBillingMode'")
    expect(componentSource).toMatch(/case 'recharge_only':\s*return t\('nav\.recharge'\)/)
    expect(componentSource).toMatch(/case 'subscription_only':\s*return t\('nav\.subscribe'\)/)
    expect(componentSource).toMatch(/path: '\/purchase'[^\n]*label: purchaseNavLabel\.value/)
  })
})

describe('AppSidebar MCP entry', () => {
  it('uses the MCP logo and shows the entry only when the deployment enables MCP', () => {
    expect(componentSource).toContain("render: () => h(Icon, { name: 'mcp' })")
    expect(componentSource).toContain('const flagMCP = makeSidebarFlag(FeatureFlags.mcp)')
    expect(componentSource).toMatch(/path: '\/settings\/mcp'[^\n]*icon: MCPIcon, featureFlag: flagMCP/)
    expect(componentSource).toMatch(/if \(flagMCP\(\)\) filtered\.push\(\{ path: '\/settings\/mcp'[^\n]*icon: MCPIcon/)
    expect(componentSource).not.toMatch(/path: '\/settings\/mcp'[^\n]*PluginIcon/)
  })
})

describe('AppSidebar hidden admin entries', () => {
  it('skips hidden items before feature flags and simple-mode filtering', () => {
    expect(componentSource).toMatch(/if \(item\.hidden\) continue\n\s*if \(item\.featureFlag && item\.featureFlag\(\) === false\) continue/)
  })

  it('hides Channel Management, Redeem Codes and Promo Codes from the admin menu', () => {
    expect(componentSource).toMatch(/path: '\/admin\/channels',\n\s*label: t\('nav\.channelManagement'\),\n\s*icon: ChannelIcon,\n\s*hideInSimpleMode: true,\n\s*hidden: true,/)
    expect(componentSource).toMatch(/path: '\/admin\/redeem'[^\n]*hidden: true/)
    expect(componentSource).toMatch(/path: '\/admin\/promo-codes'[^\n]*hidden: true/)
  })

  it('hides the self-service Channel Status entry (My Account and regular users)', () => {
    expect(componentSource).toMatch(/path: '\/monitor'[^\n]*hidden: true/)
  })

  it('keeps the user-side Redeem entry visible', () => {
    expect(componentSource).toMatch(/path: '\/redeem'(?![^\n]*hidden: true)/)
  })
})

describe('AppSidebar usage guide entry', () => {
  it('lists the usage guide right after API Keys in the shared self nav (My Account + regular users)', () => {
    expect(componentSource).toMatch(
      /\{ path: '\/keys', label: t\('nav\.apiKeys'\), icon: KeyIcon \},\n\s*\{ path: '\/guide\.html', label: t\('nav\.usageGuide'\), icon: BookIcon, href: '\/guide\.html' \},/
    )
  })

  it('renders href items as a new-tab anchor instead of a router-link in both menus', () => {
    const anchors = componentSource.match(/<a\n\s*v-if="item\.href"\n\s*:href="item\.href"\n\s*target="_blank"\n\s*rel="noopener noreferrer"/g) ?? []
    expect(anchors.length).toBe(2)
  })
})

describe('AppSidebar distributor entry', () => {
  it('shows the Distributor Center entry only when the distributor store says so', () => {
    expect(componentSource).toContain('const flagDistributor = () => distributorStore.isDistributor')
    expect(componentSource).toMatch(/path: '\/distributor'[^\n]*featureFlag: flagDistributor/)
  })

  it('loads the distributor identity once on login and resets on user change', () => {
    expect(componentSource).toContain('void distributorStore.load()')
    expect(componentSource).toContain('distributorStore.reset()')
  })
})

describe('AppSidebar referral entries', () => {
  it('shows the user 邀请有礼 entry only when the referral store says visible', () => {
    expect(componentSource).toContain('const flagReferral = () => referralStore.visible')
    expect(componentSource).toMatch(/path: '\/referral', label: t\('nav\.referral'\)[^\n]*featureFlag: flagReferral/)
  })

  it('loads referral eligibility on login and resets on user change', () => {
    expect(componentSource).toContain('void referralStore.load()')
    expect(componentSource).toContain('referralStore.reset()')
  })

  it('adds the admin 邀请裂变 group with rewards / coupons / settings', () => {
    expect(componentSource).toMatch(/path: '\/admin\/referral',\n\s*label: t\('nav\.referralAdmin'\)/)
    expect(componentSource).toContain("{ path: '/admin/referral/rewards', label: t('nav.referralRewards')")
    expect(componentSource).toContain("{ path: '/admin/referral/coupons', label: t('nav.referralCoupons')")
    expect(componentSource).toContain("{ path: '/admin/referral/settings', label: t('nav.referralSettings')")
  })
})
