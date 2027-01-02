<template>
  <AppLayout>
    <div class="mx-auto max-w-4xl space-y-6">
      <div v-if="loading" class="flex items-center justify-center py-20">
        <div class="h-8 w-8 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div>
      </div>
      <template v-else>
        <!-- Tab Switcher (hide during payment and subscription confirm) -->
        <div v-if="tabs.length > 1 && paymentPhase === 'select' && !selectedPlan" class="flex space-x-1 rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
          <button v-for="tab in tabs" :key="tab.key"
            class="flex-1 rounded-lg px-4 py-2.5 text-sm font-medium transition-all"
            :class="activeTab === tab.key ? 'bg-white text-gray-900 shadow dark:bg-dark-700 dark:text-white' : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-300'"
            @click="activeTab = tab.key">{{ tab.label }}</button>
        </div>
        <!-- Payment in progress (shared by recharge and subscription) -->
        <template v-if="paymentPhase === 'paying'">
          <div
            v-if="lastOrderDiscount"
            class="rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-800 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-200"
            data-testid="order-discount"
          >
            {{ t('referral.purchase.orderDiscount', { amount: formatPaymentAmount(lastOrderDiscount.amount, lastOrderDiscount.currency, localeCode) }) }}
          </div>
          <PaymentStatusPanel
            :order-id="paymentState.orderId"
            :amount="paymentState.amount"
            :pay-amount="paymentState.payAmount"
            :qr-code="paymentState.qrCode"
            :expires-at="paymentState.expiresAt"
            :payment-type="paymentState.paymentType"
            :pay-url="paymentState.payUrl"
            :order-type="paymentState.orderType"
            :currency="paymentState.currency || selectedCurrency"
            :out-trade-no="paymentState.outTradeNo"
            :mobile-alipay-deep-link="paymentState.alipayMobilePrecreateDeepLink"
            @done="onPaymentDone"
            @success="onPaymentSuccess"
            @settled="onPaymentSettled"
          />
        </template>
        <!-- Tab content (select phase) -->
        <template v-else>
          <!-- Neither top-up nor subscriptions available (balance recharge disabled via API while subscriptions are off) -->
          <div v-if="tabs.length === 0" class="card py-16 text-center">
            <p class="text-gray-500 dark:text-gray-400">{{ t('payment.billingUnavailable') }}</p>
          </div>
          <!-- Top-up Tab -->
          <template v-else-if="activeTab === 'recharge'">
            <!-- Recharge Account Card -->
            <div class="card p-5">
              <p class="text-xs font-medium text-gray-400 dark:text-gray-500">{{ t('payment.rechargeAccount') }}</p>
              <p class="mt-1 text-base font-semibold text-gray-900 dark:text-white">{{ user?.username || '' }}</p>
              <p class="mt-0.5 text-sm font-medium text-green-600 dark:text-green-400">{{ t('payment.currentBalance') }}: {{ formatBalanceAmount(user?.balance || 0) }}</p>
            </div>
            <div v-if="enabledMethods.length === 0" class="card py-16 text-center">
              <p class="text-gray-500 dark:text-gray-400">{{ t('payment.notAvailable') }}</p>
            </div>
            <template v-else>
            <div class="card p-6">
              <!-- 充值赠送活动文案（后台 Markdown 配置，空则不渲染） -->
              <div
                v-if="renderedBonusNotice"
                class="mb-5 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm leading-relaxed text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-100 [&_a]:font-medium [&_a]:underline [&_h1]:text-base [&_h1]:font-semibold [&_h2]:text-base [&_h2]:font-semibold [&_h3]:text-sm [&_h3]:font-semibold [&_ol]:my-1 [&_ol]:ml-5 [&_ol]:list-decimal [&_p]:my-1 [&_strong]:font-semibold [&_ul]:my-1 [&_ul]:ml-5 [&_ul]:list-disc"
                data-testid="recharge-bonus-notice"
                v-html="renderedBonusNotice"
              ></div>
              <AmountInput
                v-model="amount"
                :amounts="[10, 20, 50, 100, 200, 500, 1000, 2000, 5000]"
                :min="globalMinAmount"
                :max="globalMaxAmount"
                :bonus-tiers="rechargeBonusTiers"
                :bonus-mode="rechargeBonusMode"
                :multiplier="balanceRechargeMultiplier"
                :currency="selectedCurrency"
              />
              <p v-if="amountError" class="mt-2 text-xs text-amber-600 dark:text-amber-300">{{ amountError }}</p>
            </div>
            <div v-if="enabledMethods.length >= 1" class="card p-6">
              <PaymentMethodSelector
                :methods="methodOptions"
                :selected="selectedMethod"
                @select="selectedMethod = $event"
              />
            </div>
            <div v-if="validAmount > 0" class="card p-6">
              <div class="space-y-2 text-sm">
                <div class="flex justify-between">
                  <span class="text-gray-500 dark:text-gray-400">{{ t('payment.paymentAmount') }}</span>
                  <span :class="discountAmount > 0 ? 'text-gray-400 line-through dark:text-gray-500' : 'text-gray-900 dark:text-white'">{{ formatSelectedPaymentAmount(validAmount) }}</span>
                </div>
                <div v-if="discountAmount > 0" class="flex justify-between" data-testid="recharge-discount-row">
                  <span class="text-gray-500 dark:text-gray-400">{{ t('payment.rechargeBonus.discountLabelWithPercent', { percent: formatRechargeBonusNumber(bonusQuote.percent) }) }}</span>
                  <span class="font-medium text-red-600 dark:text-red-400">-{{ formatSelectedPaymentAmount(discountAmount) }}</span>
                </div>
                <div v-if="feeRate > 0" class="flex justify-between">
                  <span class="text-gray-500 dark:text-gray-400">{{ t('payment.fee') }} ({{ feeRate }}%)</span>
                  <span class="text-gray-900 dark:text-white">{{ formatSelectedPaymentAmount(feeAmount) }}</span>
                </div>
                <div v-if="showActualPay" class="flex justify-between border-t border-gray-200 pt-2 dark:border-dark-600">
                  <span class="font-medium text-gray-700 dark:text-gray-300">{{ t('payment.actualPay') }}</span>
                  <span class="text-lg font-bold text-primary-600 dark:text-primary-400">{{ formatSelectedPaymentAmount(totalAmount) }}</span>
                </div>
                <div v-if="showBonusRow" class="flex justify-between" :class="{ 'border-t border-gray-200 pt-2 dark:border-dark-600': !showActualPay }" data-testid="recharge-bonus-row">
                  <span class="text-gray-500 dark:text-gray-400">{{ t('payment.rechargeBonus.amountLabelWithPercent', { percent: formatRechargeBonusNumber(bonusQuote.percent) }) }}</span>
                  <span class="font-medium text-red-600 dark:text-red-400">+{{ formatBalanceAmount(bonusQuote.bonus) }}</span>
                </div>
                <div v-if="showCreditedBalance" class="flex justify-between" :class="{ 'border-t border-gray-200 pt-2 dark:border-dark-600': !showActualPay && !showBonusRow }" data-testid="recharge-credited-row">
                  <span class="text-gray-500 dark:text-gray-400">{{ t('payment.creditedBalance') }}</span>
                  <span :class="bonusQuote.percent > 0 ? 'font-semibold text-gray-900 dark:text-white' : 'text-gray-900 dark:text-white'">{{ formatBalanceAmount(creditedAmount) }}</span>
                </div>
                <p v-if="balanceRechargeMultiplier !== 1" class="border-t border-gray-200 pt-2 text-xs text-gray-500 dark:border-dark-600 dark:text-gray-400">
                  {{ t('payment.rechargeRatePreview', { currency: selectedCurrency, usd: formatBalanceRechargeMultiplier(balanceRechargeMultiplier) }) }}
                </p>
              </div>
            </div>
            <button :class="['btn w-full py-3 text-base font-medium', paymentButtonClass]" :disabled="!canSubmit || submitting" @click="handleSubmitRecharge">
              <span v-if="submitting" class="flex items-center justify-center gap-2">
                <span class="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></span>
                {{ t('common.processing') }}
              </span>
              <span v-else>{{ t('payment.createOrder') }} {{ formatSelectedPaymentAmount(totalAmount) }}</span>
            </button>
            </template>
          </template>
          <!-- Subscribe Tab -->
          <template v-else-if="activeTab === 'subscription'">
            <!-- Subscription confirm (inline, replaces plan list) -->
            <template v-if="selectedPlan">
              <div class="card p-5">
                <!-- Header: platform badge + plan name -->
                <div class="mb-3 flex flex-wrap items-center gap-2">
                  <span :class="['rounded-md border px-2 py-0.5 text-xs font-medium', planBadgeClass]">
                    {{ platformLabel(selectedPlan.group_platform || '') }}
                  </span>
                  <h3 class="text-lg font-bold text-gray-900 dark:text-white">{{ selectedPlan.name }}</h3>
                </div>
                <!-- Price -->
                <div class="flex items-baseline gap-2">
                  <span v-if="selectedPlan.original_price" class="text-sm text-gray-400 line-through dark:text-gray-500">
                    {{ formatSelectedSubscriptionPaymentAmount(selectedPlan.original_price) }}
                  </span>
                  <span :class="['text-3xl font-bold', planTextClass]">{{ subscriptionHeaderPriceText }}</span>
                  <span class="text-sm text-gray-500 dark:text-gray-400">/ {{ planValiditySuffix }}</span>
                </div>
                <!-- Description -->
                <p v-if="selectedPlan.description" class="mt-2 text-sm leading-relaxed text-gray-500 dark:text-gray-400">
                  {{ selectedPlan.description }}
                </p>
                <!-- Rate + Limits grid -->
                <div class="mt-3 grid grid-cols-2 gap-3">
                  <div>
                    <span class="text-xs text-gray-400 dark:text-gray-500">{{ t('payment.planCard.rate') }}</span>
                    <div class="flex items-baseline">
                      <span :class="['text-lg font-bold', planTextClass]">×{{ selectedPlan.rate_multiplier ?? 1 }}</span>
                    </div>
                  </div>
                  <div v-if="planHasPeakRate(selectedPlan)">
                    <span class="text-xs text-gray-400 dark:text-gray-500">{{ t('payment.planCard.peakRate') }}</span>
                    <div class="text-sm font-semibold text-amber-700 dark:text-amber-300">
                      {{ planPeakRateLabel(selectedPlan) }}
                    </div>
                  </div>
                  <div v-if="selectedPlan.daily_limit_usd != null">
                    <span class="text-xs text-gray-400 dark:text-gray-500">{{ t('payment.planCard.dailyLimit') }}</span>
                    <div class="text-lg font-semibold text-gray-800 dark:text-gray-200">${{ selectedPlan.daily_limit_usd }}</div>
                  </div>
                  <div v-if="selectedPlan.weekly_limit_usd != null">
                    <span class="text-xs text-gray-400 dark:text-gray-500">{{ t('payment.planCard.weeklyLimit') }}</span>
                    <div class="text-lg font-semibold text-gray-800 dark:text-gray-200">${{ selectedPlan.weekly_limit_usd }}</div>
                  </div>
                  <div v-if="selectedPlan.monthly_limit_usd != null">
                    <span class="text-xs text-gray-400 dark:text-gray-500">{{ t('payment.planCard.monthlyLimit') }}</span>
                    <div class="text-lg font-semibold text-gray-800 dark:text-gray-200">${{ selectedPlan.monthly_limit_usd }}</div>
                  </div>
                  <div v-if="selectedPlan.daily_limit_usd == null && selectedPlan.weekly_limit_usd == null && selectedPlan.monthly_limit_usd == null">
                    <span class="text-xs text-gray-400 dark:text-gray-500">{{ t('payment.planCard.quota') }}</span>
                    <div class="text-lg font-semibold text-gray-800 dark:text-gray-200">{{ t('payment.planCard.unlimited') }}</div>
                  </div>
                </div>
              </div>
              <div v-if="renewTarget" class="card border-primary-200 bg-primary-50/60 p-4 dark:border-primary-500/30 dark:bg-primary-500/10" data-testid="renew-target">
                <p class="text-sm font-semibold text-gray-900 dark:text-white">续费到：{{ renewTarget.plan.group_name || renewTarget.plan.name }} 席位</p>
                <p v-if="renewTarget.seat.provisioning" class="mt-1 text-xs text-gray-600 dark:text-gray-300">
                  {{ t('userSubscriptions.preparingNotice') }}，续费天数会一并累加
                </p>
                <p v-else class="mt-1 text-xs text-gray-600 dark:text-gray-300">
                  {{ renewTarget.seat.expired ? '已于' : '当前到期' }} {{ formatSeatDate(renewTarget.seat.expires_at) }}{{ renewTarget.seat.expired ? ' 到期' : '' }} → 续费后到期 <b class="text-primary-700 dark:text-primary-300">{{ renewedExpiryText }}</b>
                </p>
                <div v-if="renewTarget.plans.length > 1" class="mt-3 grid gap-2 sm:grid-cols-2" role="group" aria-label="续费版本">
                  <button
                    v-for="option in renewTarget.plans"
                    :key="option.id"
                    type="button"
                    :class="['flex items-center justify-between gap-2 rounded-xl border px-3 py-2.5 text-left text-sm transition-colors',
                      option.id === selectedPlan.id ? 'border-primary-500 bg-white ring-1 ring-primary-500 dark:bg-dark-800' : 'border-gray-200 bg-white hover:border-primary-300 dark:border-dark-600 dark:bg-dark-800']"
                    :aria-pressed="option.id === selectedPlan.id"
                    :data-testid="`renew-plan-${option.id}`"
                    @click="switchRenewalPlan(option)"
                  >
                    <span class="font-medium text-gray-900 dark:text-white">
                      {{ option.name }}
                      <span v-if="option.id === renewTarget.seat.last_plan_id" class="ml-1 rounded bg-primary-100 px-1.5 py-0.5 text-[11px] font-medium text-primary-700 dark:bg-primary-500/20 dark:text-primary-300">上次购买</span>
                    </span>
                    <span class="shrink-0 font-semibold text-gray-900 dark:text-white">{{ formatSelectedSubscriptionPaymentAmount(option.price) }}</span>
                  </button>
                </div>
              </div>
              <GoreachSubscriptionPitch section="confirm" :renewing="!!renewTarget" :expired="!!renewTarget?.seat.expired" />
              <div v-if="subMethodOptions.length >= 1" class="card p-6">
                <PaymentMethodSelector
                  :methods="subMethodOptions"
                  :selected="selectedMethod"
                  @select="selectedMethod = $event"
                />
                <p v-if="balanceOffered && !balanceSufficient" class="mt-2 text-xs text-amber-600 dark:text-amber-300" data-testid="balance-not-enough">
                  {{ t('payment.balancePay.notEnough', { balance: formatBalancePayAmount(userBalance) }) }}
                </p>
                <dl v-if="balanceSelected" class="mt-3 space-y-1 text-sm" data-testid="balance-summary">
                  <div class="flex justify-between">
                    <dt class="text-gray-500 dark:text-gray-400">{{ t('payment.currentBalance') }}</dt>
                    <dd class="text-gray-900 dark:text-white">{{ formatBalancePayAmount(userBalance) }}</dd>
                  </div>
                  <div v-if="balanceSufficient && !quotePending" class="flex justify-between">
                    <dt class="text-gray-500 dark:text-gray-400">{{ t('payment.balancePay.balanceAfter') }}</dt>
                    <dd class="font-medium text-gray-900 dark:text-white">{{ formatBalancePayAmount(userBalance - balanceDue) }}</dd>
                  </div>
                </dl>
              </div>
              <!-- 订阅减免券：有可用券时出现；确认页金额全部来自服务端报价 -->
              <div v-if="showCouponSection" class="card p-6" data-testid="coupon-section">
                <div class="flex items-center justify-between">
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('referral.purchase.title') }}</h4>
                  <span class="text-xs text-gray-500 dark:text-gray-400">{{ selectedCouponIds.length }} / {{ maxCouponsPerOrder }}</span>
                </div>
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('referral.purchase.hint', { max: maxCouponsPerOrder }) }}</p>
                <ul class="mt-3 space-y-2">
                  <li v-for="c in availableCoupons" :key="c.id" :data-testid="`coupon-option-${c.id}`">
                    <label
                      :class="['flex items-center gap-3 rounded-xl border px-3 py-2.5 text-sm transition-colors',
                        isCouponSelected(c.id) ? 'border-primary-300 bg-primary-50/60 dark:border-primary-500/40 dark:bg-primary-500/10' : 'border-gray-100 dark:border-dark-700',
                        isCouponDisabled(c.id) ? 'cursor-not-allowed opacity-50' : 'cursor-pointer']"
                    >
                      <input
                        type="checkbox"
                        class="h-4 w-4 rounded border-gray-300 text-primary-600"
                        :checked="isCouponSelected(c.id)"
                        :disabled="isCouponDisabled(c.id)"
                        :data-testid="`coupon-checkbox-${c.id}`"
                        @change="toggleCoupon(c.id, ($event.target as HTMLInputElement).checked)"
                      />
                      <span class="font-semibold text-gray-900 dark:text-white">{{ t('referral.purchase.couponFace', { face: c.face_usd }) }}</span>
                      <span class="ml-auto text-xs text-gray-500 dark:text-gray-400">{{ t('referral.purchase.expiresOn', { date: formatCouponDate(c.expires_at) }) }}</span>
                    </label>
                  </li>
                </ul>
                <p v-if="maxCouponsPerOrder > 0 && selectedCouponIds.length >= maxCouponsPerOrder && availableCoupons.length > maxCouponsPerOrder" class="mt-2 text-xs text-gray-400 dark:text-gray-500">
                  {{ t('referral.purchase.maxReached', { max: maxCouponsPerOrder }) }}
                </p>
                <div v-if="quoteError" class="mt-2 text-xs text-amber-600 dark:text-amber-300" data-testid="coupon-quote-error">
                  <p>{{ quoteError }}</p>
                  <p>{{ t('referral.purchase.quoteFailed') }}</p>
                </div>
                <p v-if="couponNotice" class="mt-2 text-xs text-red-600 dark:text-red-400" data-testid="coupon-notice">{{ couponNotice }}</p>
              </div>
              <div v-if="couponQuoteMode" class="card p-6" data-testid="quote-summary">
                <p v-if="quoteLoading" class="mb-2 flex items-center gap-2 text-xs text-gray-500 dark:text-gray-400" data-testid="quote-loading">
                  <span class="h-3 w-3 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"></span>
                  {{ t('referral.purchase.quoting') }}
                </p>
                <div v-if="displayQuote" :class="['space-y-2 text-sm transition-opacity', quotePending ? 'opacity-60' : '']">
                  <div class="flex justify-between">
                    <span class="text-gray-500 dark:text-gray-400">{{ t('referral.purchase.originalPrice') }}</span>
                    <span
                      :class="displayQuote.discount_amount > 0 ? 'text-gray-400 line-through dark:text-gray-500' : 'text-gray-900 dark:text-white'"
                      data-testid="quote-original"
                    >{{ formatQuoteAmount(displayQuote.original_amount) }}</span>
                  </div>
                  <div v-if="displayQuote.discount_amount > 0" class="flex justify-between">
                    <span class="text-gray-500 dark:text-gray-400">{{ t('referral.purchase.discount') }}</span>
                    <span class="font-medium text-red-600 dark:text-red-400" data-testid="quote-discount">−{{ formatQuoteAmount(displayQuote.discount_amount) }}</span>
                  </div>
                  <div v-if="displayQuote.fee_amount > 0" class="flex justify-between">
                    <span class="text-gray-500 dark:text-gray-400">{{ t('payment.fee') }}</span>
                    <span class="text-gray-900 dark:text-white" data-testid="quote-fee">{{ formatQuoteAmount(displayQuote.fee_amount) }}</span>
                  </div>
                  <div class="flex justify-between border-t border-gray-200 pt-2 dark:border-dark-600">
                    <span class="font-medium text-gray-700 dark:text-gray-300">{{ t('payment.actualPay') }}</span>
                    <span class="text-lg font-bold text-primary-600 dark:text-primary-400" data-testid="quote-pay">{{ formatQuoteAmount(displayQuote.pay_amount) }}</span>
                  </div>
                </div>
              </div>
              <div v-else-if="subFeeRate > 0 && selectedPlan.price > 0" class="card p-6">
                <div class="space-y-2 text-sm">
                  <div class="flex justify-between">
                    <span class="text-gray-500 dark:text-gray-400">{{ t('payment.amountLabel') }}</span>
                    <span class="text-gray-900 dark:text-white">{{ formatSelectedPaymentAmount(subPaymentAmount) }}</span>
                  </div>
                  <div class="flex justify-between">
                    <span class="text-gray-500 dark:text-gray-400">{{ t('payment.fee') }} ({{ subFeeRate }}%)</span>
                    <span class="text-gray-900 dark:text-white">{{ formatSelectedPaymentAmount(subFeeAmount) }}</span>
                  </div>
                  <div class="flex justify-between border-t border-gray-200 pt-2 dark:border-dark-600">
                    <span class="font-medium text-gray-700 dark:text-gray-300">{{ t('payment.actualPay') }}</span>
                    <span class="text-lg font-bold text-primary-600 dark:text-primary-400">{{ formatSelectedPaymentAmount(subTotalAmount) }}</span>
                  </div>
                </div>
              </div>
              <button :class="['btn w-full py-3 text-base font-medium', paymentButtonClass]" :disabled="!canSubmitSubscription || submitting" @click="confirmSubscribe">
                <span v-if="submitting" class="flex items-center justify-center gap-2">
                  <span class="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></span>
                  {{ t('common.processing') }}
                </span>
                <span v-else-if="balanceSelected">{{ t('payment.balancePay.submit', { amount: subscriptionButtonAmountText }) }}</span>
                <span v-else>{{ t('payment.createOrder') }} {{ subscriptionButtonAmountText }}</span>
              </button>
              <button class="btn btn-secondary w-full" @click="selectedPlan = null">{{ t('common.cancel') }}</button>
            </template>
            <!-- Plan list -->
            <template v-else>
              <div v-if="checkout.plans.length === 0" class="card py-16 text-center">
                <Icon name="gift" size="xl" class="mx-auto mb-3 text-gray-300 dark:text-dark-600" />
                <p class="text-gray-500 dark:text-gray-400">{{ t('payment.noPlans') }}</p>
              </div>
              <template v-else>
                <div v-if="seats.length > 0" class="card p-5" data-testid="my-seats">
                  <p class="text-sm font-semibold text-gray-900 dark:text-white">我的席位</p>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">续费会顺延对应席位，不会新开席位；已到期的席位从付款时起算。</p>
                  <ul class="mt-3 space-y-2">
                    <li v-for="seat in seats" :key="seat.seat.subscription_id"
                      class="flex flex-wrap items-center gap-3 rounded-xl border border-gray-100 px-3 py-2.5 dark:border-dark-700">
                      <span class="rounded-md bg-primary-50 px-2 py-0.5 text-xs font-semibold text-primary-700 dark:bg-primary-500/10 dark:text-primary-300">{{ seat.plan.name }}</span>
                      <span class="min-w-0 flex-1 text-xs text-gray-600 dark:text-gray-300">
                        <template v-if="seat.seat.provisioning">{{ t('userSubscriptions.preparingNotice') }}</template>
                        <template v-else>
                          <span v-if="seat.seat.expired" class="text-red-600 dark:text-red-400">已于 {{ formatSeatDate(seat.seat.expires_at) }} 到期</span>
                          <template v-else>到期 {{ formatSeatDate(seat.seat.expires_at) }}（剩余 {{ getDaysRemaining(seat.seat.expires_at) }} 天）</template>
                        </template>
                      </span>
                      <button class="btn btn-primary px-4 py-1.5 text-xs" :data-testid="`renew-seat-${seat.seat.subscription_id}`" @click="renewSeat(seat)">续费</button>
                    </li>
                  </ul>
                </div>
                <GoreachSubscriptionPitch section="intro" />
                <div v-if="planMatrix.cards.length > 0" class="grid grid-cols-1 items-start gap-5 lg:grid-cols-2" data-testid="goreach-plan-grid">
                  <GoreachPlanCard v-for="card in planMatrix.cards" :key="card.tier" :card="card" :renewal-plan-ids="renewalPlanIdsOf(card)" @select="selectPlan" />
                </div>
                <div v-if="planMatrix.unmatched.length > 0" :class="planGridClass">
                  <SubscriptionPlanCard v-for="plan in planMatrix.unmatched" :key="plan.id" :plan="plan" :active-subscriptions="activeSubscriptions" :seat-renewal="!!singleSeatFor(plan)" @select="selectPlan" />
                </div>
              </template>
              <!-- Active subscriptions (compact, below plan list) -->
              <div v-if="activeSubscriptions.length > 0">
                <p class="mb-2 text-xs font-medium text-gray-400 dark:text-gray-500">{{ t('payment.activeSubscription') }}</p>
                <div class="space-y-2">
                  <div v-for="sub in activeSubscriptions" :key="sub.id"
                    class="flex items-center gap-3 rounded-xl border border-gray-100 bg-white px-3 py-2 dark:border-dark-700 dark:bg-dark-800">
                    <div :class="['h-6 w-1 shrink-0 rounded-full', platformAccentBarClass(sub.group?.platform || '')]" />
                    <div class="min-w-0 flex-1">
                      <div class="flex items-center gap-1.5">
                        <span class="truncate text-xs font-semibold text-gray-900 dark:text-white">{{ sub.group?.name || t('payment.groupFallback', { id: sub.group_id }) }}</span>
                        <span :class="['shrink-0 rounded-full px-1.5 py-0.5 text-[9px] font-medium', platformBadgeLightClass(sub.group?.platform || '')]">{{ platformLabel(sub.group?.platform || '') }}</span>
                      </div>
                      <div class="flex flex-wrap gap-x-3 text-[11px] text-gray-400 dark:text-gray-500">
                        <span>{{ t('payment.planCard.rate') }}: ×{{ sub.group?.rate_multiplier ?? 1 }}</span>
                        <span v-if="subscriptionHasPeakRate(sub)">{{ t('payment.planCard.peakRate') }}: {{ subscriptionPeakRateLabel(sub) }}</span>
                        <span v-if="sub.group?.daily_limit_usd == null && sub.group?.weekly_limit_usd == null && sub.group?.monthly_limit_usd == null">{{ t('payment.planCard.quota') }}: {{ t('payment.planCard.unlimited') }}</span>
                        <span v-if="sub.provisioning">{{ t('userSubscriptions.preparingNotice') }}</span>
                        <span v-else-if="sub.expires_at">{{ t('userSubscriptions.daysRemaining', { days: getDaysRemaining(sub.expires_at) }) }}</span>
                        <span v-else>{{ t('userSubscriptions.noExpiration') }}</span>
                      </div>
                    </div>
                    <span :class="['badge shrink-0 text-[10px]', sub.provisioning ? 'badge-warning' : 'badge-success']">{{ sub.provisioning ? t('userSubscriptions.preparing') : t('userSubscriptions.status.active') }}</span>
                  </div>
                </div>
              </div>
              <GoreachSubscriptionPitch v-if="checkout.plans.length > 0" section="details" />
            </template>
          </template>
        </template>
        <div v-if="(checkout.help_text || checkout.help_image_url) && paymentPhase === 'select' && !selectedPlan" class="card p-4">
          <div class="flex flex-col items-center gap-3">
            <img v-if="checkout.help_image_url" :src="checkout.help_image_url" alt=""
              class="h-40 max-w-full cursor-pointer rounded-lg object-contain transition-opacity hover:opacity-80"
              @click="previewImage = checkout.help_image_url" />
            <div v-if="checkout.help_text" class="markdown-body w-full overflow-x-auto break-words" v-html="renderedHelpText"></div>
          </div>
        </div>
      </template>
    </div>
    <!-- Renewal Plan Selection Modal -->
    <Teleport to="body">
      <Transition name="modal">
        <div v-if="showRenewalModal" class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm p-4" @click.self="closeRenewalModal">
          <div class="relative flex max-h-full w-full max-w-lg flex-col rounded-2xl border border-gray-200 bg-white p-6 shadow-2xl dark:border-dark-700 dark:bg-dark-900">
            <!-- Close button -->
            <button class="absolute right-4 top-4 rounded-lg p-1 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700 dark:hover:text-gray-200" @click="closeRenewalModal">
              <svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" /></svg>
            </button>
            <h3 class="mb-4 shrink-0 text-lg font-semibold text-gray-900 dark:text-white">{{ t('payment.selectPlan') }}</h3>
            <div class="min-h-0 space-y-4 overflow-y-auto">
              <SubscriptionPlanCard v-for="plan in renewalPlans" :key="plan.id" :plan="plan" :active-subscriptions="activeSubscriptions" @select="selectPlanFromModal" />
            </div>
          </div>
        </div>
      </Transition>
    </Teleport>
    <!-- Image Preview Overlay -->
    <Teleport to="body">
      <Transition name="modal">
        <div v-if="previewImage" class="fixed inset-0 z-[60] flex items-center justify-center bg-black/70 backdrop-blur-sm" @click="previewImage = ''">
          <img :src="previewImage" alt="" class="max-h-[85vh] max-w-[90vw] rounded-xl object-contain shadow-2xl" />
        </div>
      </Transition>
    </Teleport>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onBeforeUnmount, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import '@/styles/announcement-markdown.css'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { usePaymentStore } from '@/stores/payment'
import { useSubscriptionStore } from '@/stores/subscriptions'
import { useAppStore } from '@/stores'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import { paymentAPI } from '@/api/payment'
import { extractApiErrorCode, extractApiErrorMessage, extractApiErrorMetadata, extractI18nErrorMessage } from '@/utils/apiError'
import { isMobileDevice } from '@/utils/device'
import { hasPeakRate, formatPeakRateWindow, serverTimezoneLabel, type PeakRateFields } from '@/utils/peak-rate'
import type { SubscriptionPlan, CheckoutInfoResponse, CreateOrderResult, OrderType, SubscriptionQuote } from '@/types/payment'
import { referralAPI, type AvailableCoupon } from '@/api/referral'
import { formatBalanceRechargeMultiplier, formatRechargeBonusNumber, normalizeRechargeBonusMode, normalizeRechargeBonusTiers, quoteRechargeBonus } from '@/utils/rechargeBonus'
import AppLayout from '@/components/layout/AppLayout.vue'
import AmountInput from '@/components/payment/AmountInput.vue'
import PaymentMethodSelector from '@/components/payment/PaymentMethodSelector.vue'
import { METHOD_ORDER, getPaymentPopupFeatures, isBuiltInAlipayMethod, isBuiltInWxpayMethod } from '@/components/payment/providerConfig'
import {
  PAYMENT_RECOVERY_STORAGE_KEY,
  buildCreateOrderPayload,
  clearPaymentRecoverySnapshot,
  decidePaymentLaunch,
  getVisibleMethods,
  normalizeVisibleMethod,
  readPaymentRecoverySnapshot,
  type PaymentRecoverySnapshot,
  writePaymentRecoverySnapshot,
} from '@/components/payment/paymentFlow'
import { platformAccentBarClass, platformBadgeLightClass, platformBadgeClass, platformTextClass, platformLabel } from '@/utils/platformColors'
import SubscriptionPlanCard from '@/components/payment/SubscriptionPlanCard.vue'
import GoreachSubscriptionPitch from '@/components/payment/GoreachSubscriptionPitch.vue'
import GoreachPlanCard from '@/components/payment/GoreachPlanCard.vue'
import { buildPlanMatrix, type TierCardModel } from '@/components/payment/planMatrix'
import { listSeats, planValidityDays, renewedExpiry, seatForPlan, type SeatEntry } from '@/components/payment/seatTier'
import PaymentStatusPanel from '@/components/payment/PaymentStatusPanel.vue'
import Icon from '@/components/icons/Icon.vue'
import { DEFAULT_PAYMENT_CURRENCY, formatPaymentAmount, normalizePaymentCurrency } from '@/components/payment/currency'
import { planValiditySuffix as validitySuffixOf } from '@/components/payment/validity'
import type { PaymentMethodOption } from '@/components/payment/PaymentMethodSelector.vue'
import { buildPaymentErrorToastMessage, describePaymentScenarioError } from './paymentUx'
import { BALANCE_PAYMENT_METHOD, balanceIdempotencyKey, clearBalanceAttempt, isDefiniteRejection, submitUntilAnswered } from './balancePayment'
import { useBalanceCurrency } from '@/composables/useBalanceCurrency'
import { hasWechatResumeQuery, parseWechatResumeRoute, saveWechatResumeCoupons, stripWechatResumeQuery, takeWechatResumeCoupons } from './paymentWechatResume'

const i18n = useI18n()
const { t } = i18n
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const paymentStore = usePaymentStore()
const subscriptionStore = useSubscriptionStore()
const appStore = useAppStore()
const { formatBalanceAmount } = useBalanceCurrency()

const user = computed(() => authStore.user)
const activeSubscriptions = computed(() => subscriptionStore.activeSubscriptions)

function getDaysRemaining(expiresAt: string): number {
  const diff = new Date(expiresAt).getTime() - Date.now()
  return Math.max(0, Math.ceil(diff / (1000 * 60 * 60 * 24)))
}

function subscriptionHasPeakRate(sub: { group?: PeakRateFields | null }): boolean {
  return hasPeakRate(sub.group)
}

function subscriptionPeakRateLabel(sub: { group?: PeakRateFields | null }): string {
  return formatPeakRateWindow(sub.group, serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset))
}

const loading = ref(true)
const submitting = ref(false)
const errorMessage = ref('')
const errorHintMessage = ref('')
const activeTab = ref<'recharge' | 'subscription'>('recharge')
const amount = ref<number | null>(null)
const selectedMethod = ref('')
const selectedPlan = ref<SubscriptionPlan | null>(null)
// Goreach 专属席位续费：当前选中套餐要续费的席位（null = 新购，落占位分组等待开通）
const renewTarget = ref<SeatEntry | null>(null)
const seats = computed(() => listSeats(checkout.value.renewal_seats, checkout.value.plans))
watch(selectedPlan, (plan) => { if (!plan) renewTarget.value = null })
const renewedExpiryText = computed(() => {
  if (!renewTarget.value || !selectedPlan.value) return ''
  return formatSeatDate(renewedExpiry(renewTarget.value.seat.expires_at, planValidityDays(selectedPlan.value)).toISOString())
})
function formatSeatDate(value: string | null | undefined): string {
  if (!value) return '—'
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? '—' : d.toLocaleDateString('zh-CN', { year: 'numeric', month: 'long', day: 'numeric' })
}
function singleSeatFor(plan: SubscriptionPlan): SeatEntry | null {
  return seatForPlan(seats.value, plan)
}
// 订阅区：按「档位 × 席位 × 版本」归并为价格卡，不符合命名约定的套餐仍用旧卡片兜底
const planMatrix = computed(() => buildPlanMatrix(checkout.value.plans))
/** 卡片内选中这些套餐即为续费用户已有的专属席位（与 selectPlan 的 singleSeatFor 判定一致） */
function renewalPlanIdsOf(card: TierCardModel<SubscriptionPlan>): number[] {
  const plans = [...Object.values(card.normal), ...Object.values(card.warranty)]
  return plans.filter((plan) => !!singleSeatFor(plan)).map((plan) => plan.id)
}
function renewSeat(seat: SeatEntry) {
  selectedPlan.value = seat.plan
  renewTarget.value = seat
  errorMessage.value = ''
}
/** 续费确认页切换普通版 / 质保版，席位不变 */
function switchRenewalPlan(plan: SubscriptionPlan) {
  selectedPlan.value = plan
  errorMessage.value = ''
}
/** 付款后刷新席位到期时间；失败不影响页面 */
async function reloadSeats() {
  try {
    const { data } = await paymentAPI.getCheckoutInfo()
    checkout.value.renewal_seats = data.renewal_seats
  } catch (err) {
    console.error('Failed to refresh renewal seats:', err)
  }
}
const previewImage = ref('')

const paymentPhase = ref<'select' | 'paying'>('select')

interface CreateOrderOptions {
  /** 订阅减免券（仅订阅订单） */
  couponIds?: number[]
  openid?: string
  wechatResumeToken?: string
  paymentType?: string
  isResume?: boolean
  mobileQrFallbackAttempted?: boolean
  /** 微信回跳续单时 OAuth 前所选的券（resume token 内的券前端不可见），仅用于 JSAPI 失败转扫码时重新下单 */
  resumeCouponIds?: number[]
}

function sessionStorageOrUndefined(): Storage | undefined {
  try {
    return typeof window !== 'undefined' ? window.sessionStorage : undefined
  } catch {
    return undefined
  }
}

/** 取消带券的待支付订单以释放券；失败（限流/网络等）返回 false，券保持预占直到订单过期后释放。 */
async function cancelOrderForCoupons(orderId: number): Promise<boolean> {
  if (!orderId) return false
  try {
    await paymentAPI.cancelOrder(orderId)
    return true
  } catch {
    return false
  }
}

interface WeixinJSBridgeLike {
  invoke(
    action: string,
    payload: Record<string, unknown>,
    callback: (result: Record<string, unknown>) => void,
  ): void
}

function emptyPaymentState(): PaymentRecoverySnapshot {
  return {
    orderId: 0,
    amount: 0,
    qrCode: '',
    expiresAt: '',
    paymentType: '',
    payUrl: '',
    outTradeNo: '',
    clientSecret: '',
    intentId: '',
    currency: '',
    countryCode: '',
    paymentEnv: '',
    payAmount: 0,
    orderType: '',
    paymentMode: '',
    resumeToken: '',
    alipayMobilePrecreateDeepLink: false,
    createdAt: 0,
  }
}

function getWeixinJSBridge(): WeixinJSBridgeLike | undefined {
  return (window as Window & { WeixinJSBridge?: WeixinJSBridgeLike }).WeixinJSBridge
}

function waitForWeixinJSBridge(timeoutMs = 4000): Promise<WeixinJSBridgeLike | null> {
  const existing = getWeixinJSBridge()
  if (existing) return Promise.resolve(existing)

  return new Promise((resolve) => {
    let settled = false
    const finish = (bridge: WeixinJSBridgeLike | null) => {
      if (settled) return
      settled = true
      document.removeEventListener('WeixinJSBridgeReady', handleReady)
      document.removeEventListener('onWeixinJSBridgeReady', handleReady)
      window.clearTimeout(timer)
      resolve(bridge)
    }
    const handleReady = () => finish(getWeixinJSBridge() ?? null)
    const timer = window.setTimeout(() => finish(getWeixinJSBridge() ?? null), timeoutMs)
    document.addEventListener('WeixinJSBridgeReady', handleReady, false)
    document.addEventListener('onWeixinJSBridgeReady', handleReady, false)
  })
}

async function invokeWechatJsapiPayment(payload: Record<string, unknown>): Promise<Record<string, unknown>> {
  const bridge = await waitForWeixinJSBridge()
  if (!bridge) {
    throw new Error('WECHAT_JSAPI_UNAVAILABLE')
  }
  return new Promise((resolve) => {
    bridge.invoke('getBrandWCPayRequest', payload, (result) => resolve(result || {}))
  })
}

const paymentState = ref<PaymentRecoverySnapshot>(emptyPaymentState())

function persistRecoverySnapshot(snapshot: PaymentRecoverySnapshot) {
  if (typeof window === 'undefined' || !snapshot.orderId) return
  writePaymentRecoverySnapshot(window.localStorage, snapshot, PAYMENT_RECOVERY_STORAGE_KEY)
}

function removeRecoverySnapshot() {
  if (typeof window === 'undefined') return
  clearPaymentRecoverySnapshot(window.localStorage, PAYMENT_RECOVERY_STORAGE_KEY)
}

function resetPayment() {
  lastOrderDiscount.value = null
  paymentPhase.value = 'select'
  paymentState.value = emptyPaymentState()
  removeRecoverySnapshot()
}

async function redirectToPaymentResult(state: PaymentRecoverySnapshot): Promise<void> {
  const query: Record<string, string | undefined> = {}
  if (state.orderId > 0) {
    query.order_id = String(state.orderId)
  }
  if (state.outTradeNo) {
    query.out_trade_no = state.outTradeNo
  }
  if (state.resumeToken) {
    query.resume_token = state.resumeToken
  }
  await router.push({
    path: '/payment/result',
    query,
  })
}

function buildWechatOAuthAuthorizeUrl(
  authorizeUrl: string,
  context: { paymentType: string; orderType: OrderType; planId?: number; orderAmount: number },
): string {
  const normalizedUrl = authorizeUrl.trim()
  if (!normalizedUrl || typeof window === 'undefined') {
    return normalizedUrl
  }

  try {
    const targetUrl = new URL(normalizedUrl, window.location.origin)
    const redirectPath = targetUrl.searchParams.get('redirect') || '/purchase'
    const redirectUrl = new URL(redirectPath, window.location.origin)
    const paymentType = normalizeVisibleMethod(context.paymentType) || context.paymentType.trim() || 'wxpay'

    redirectUrl.searchParams.set('payment_type', paymentType)
    redirectUrl.searchParams.set('order_type', context.orderType)

    if (context.planId) {
      redirectUrl.searchParams.set('plan_id', String(context.planId))
    } else {
      redirectUrl.searchParams.delete('plan_id')
    }

    if (context.orderAmount > 0) {
      redirectUrl.searchParams.set('amount', String(context.orderAmount))
    } else {
      redirectUrl.searchParams.delete('amount')
    }

    targetUrl.searchParams.set('redirect', `${redirectUrl.pathname}${redirectUrl.search}`)
    return targetUrl.toString()
  } catch {
    return normalizedUrl
  }
}

function onPaymentDone() {
  const wasSubscription = paymentState.value.orderType === 'subscription'
  resetPayment()
  selectedPlan.value = null
  if (wasSubscription) {
    void reloadSeats()
    subscriptionStore.fetchActiveSubscriptions(true).catch(() => {})
  }
}

async function onPaymentSuccess() {
  const completedPayment = { ...paymentState.value }
  removeRecoverySnapshot()
  authStore.refreshUser()
  if (paymentState.value.orderType === 'subscription') {
    subscriptionStore.fetchActiveSubscriptions(true).catch(() => {})
  }
  await redirectToPaymentResult(completedPayment)
}

function onPaymentSettled() {
  removeRecoverySnapshot()
}

// All checkout data from single API call
const checkout = ref<CheckoutInfoResponse>({
  methods: {}, global_min: 0, global_max: 0,
  plans: [], balance_disabled: false, balance_recharge_multiplier: 1, subscription_usd_to_cny_rate: 0, recharge_fee_rate: 0, help_text: '', help_image_url: '', stripe_publishable_key: '',
  recharge_bonus_tiers: [], recharge_bonus_mode: 'bonus', recharge_bonus_notice: '',
})

const renderedHelpText = computed(() => DOMPurify.sanitize(
  marked.parse(checkout.value.help_text || '', { async: false, gfm: true, breaks: false }),
))

// 充值赠送活动文案：后台 Markdown 配置，空字符串时金额卡顶部不渲染
const renderedBonusNotice = computed(() => {
  const raw = (checkout.value.recharge_bonus_notice || '').trim()
  if (!raw) return ''
  return DOMPurify.sanitize(marked.parse(raw, { async: false, gfm: true, breaks: true }))
})

// 订阅功能开关（public settings 的 subscription_enabled，opt-out）。关闭后购买页只保留充值：
// 不再渲染「订阅」tab，只剩单个 tab 时顶部切换器也随之隐藏。
const subscriptionEnabled = computed(() => resolveFeatureFlag(appStore.cachedPublicSettings, FeatureFlags.subscription))

const tabs = computed(() => {
  const result: { key: 'recharge' | 'subscription'; label: string }[] = []
  if (!checkout.value.balance_disabled) result.push({ key: 'recharge', label: t('payment.tabTopUp') })
  if (subscriptionEnabled.value) result.push({ key: 'subscription', label: t('payment.tabSubscribe') })
  return result
})

// tab 列表随 checkout（balance_disabled）与订阅开关变化。当前 tab 不在列表里时收敛到第一个可用 tab，
// 两个方向都覆盖：关闭订阅 → 回到充值；仅订阅站点重新打开订阅 → 进入订阅。列表为空时模板展示不可用提示。
watch(tabs, (available) => {
  if (available.some((tab) => tab.key === activeTab.value)) return
  const leavingSubscription = activeTab.value === 'subscription'
  activeTab.value = available[0]?.key ?? 'recharge'
  if (leavingSubscription) selectedPlan.value = null
})

const visibleMethods = computed(() => getVisibleMethods(checkout.value.methods))
const enabledMethods = computed(() => Object.keys(visibleMethods.value))
const validAmount = computed(() => amount.value ?? 0)
const balanceRechargeMultiplier = computed(() => {
  const multiplier = checkout.value.balance_recharge_multiplier
  return Number.isFinite(multiplier) && multiplier > 0 ? multiplier : 1
})
// 订阅 CNY 换算汇率（1 USD = X CNY）。0 = 未配置，订阅保持 price 直付（与后端 opt-in 条件严格镜像）。
const subscriptionUsdToCnyRate = computed(() => {
  const rate = checkout.value.subscription_usd_to_cny_rate
  return Number.isFinite(rate) && rate > 0 ? rate : 0
})
const rechargeBonusTiers = computed(() => normalizeRechargeBonusTiers(checkout.value.recharge_bonus_tiers))
const rechargeBonusMode = computed(() => normalizeRechargeBonusMode(checkout.value.recharge_bonus_mode))

// Adaptive grid: center single card, 2-col for 2 plans, 3-col for 3+
const planGridClass = computed(() => {
  const n = planMatrix.value.unmatched.length
  if (n <= 2) return 'grid grid-cols-1 gap-5 sm:grid-cols-2'
  return 'grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-3'
})

// Check if an amount fits a method's [min, max]. 0 = no limit.
function amountFitsMethod(amt: number, methodType: string): boolean {
  if (amt <= 0) return true
  const ml = visibleMethods.value[methodType]
  if (!ml) return false
  if (ml.single_min > 0 && amt < ml.single_min) return false
  if (ml.single_max > 0 && amt > ml.single_max) return false
  return true
}

// Visible methods decide the amount range shown to users.
const globalMinAmount = computed(() => {
  const limits = Object.values(visibleMethods.value)
  if (limits.length === 0) return 0
  if (limits.some(limit => limit.single_min <= 0)) return 0
  return Math.min(...limits.map(limit => limit.single_min))
})
const globalMaxAmount = computed(() => {
  const limits = Object.values(visibleMethods.value)
  if (limits.length === 0) return 0
  if (limits.some(limit => limit.single_max <= 0)) return 0
  return Math.max(...limits.map(limit => limit.single_max))
})

// Selected method's limits (for validation and error messages)
const selectedLimit = computed(() => visibleMethods.value[selectedMethod.value])
// 余额支付只出现在订阅确认步骤，且仅当后端给出余额币种（老后端没有）
const userBalance = computed(() => Number(user.value?.balance) || 0)
const balanceCurrency = computed(() => checkout.value.balance_currency || '')
const balanceOffered = computed(() => activeTab.value === 'subscription' && !!selectedPlan.value
  && !!balanceCurrency.value && userBalance.value > 0)
const balanceSelected = computed(() => balanceOffered.value && selectedMethod.value === BALANCE_PAYMENT_METHOD)
// 确认步骤按余额计价：已选余额，或根本没有网关方式（此时不预选，但价格按余额展示）
const balancePricing = computed(() => balanceSelected.value || (balanceOffered.value && enabledMethods.value.length === 0))
const selectedCurrency = computed(() => normalizePaymentCurrency(balancePricing.value ? balanceCurrency.value : selectedLimit.value?.currency))
const localeCode = computed(() => {
  const raw = i18n.locale as unknown
  if (typeof raw === 'string') return raw
  if (raw && typeof raw === 'object' && 'value' in raw) {
    return String((raw as { value?: string }).value || '')
  }
  return undefined
})

function currencyFractionDigits(currency: string): number {
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency,
    }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function roundPaymentAmount(value: number, currency: string): number {
  if (!Number.isFinite(value)) return 0
  const factor = 10 ** currencyFractionDigits(currency)
  return Math.round(value * factor) / factor
}

function ceilPaymentAmount(value: number, currency: string): number {
  if (!Number.isFinite(value)) return 0
  const factor = 10 ** currencyFractionDigits(currency)
  return Math.ceil(value * factor) / factor
}

function subscriptionPaymentAmountForCurrency(value: number, currency: string): number {
  const rate = subscriptionUsdToCnyRate.value
  if (rate <= 0 || currency !== DEFAULT_PAYMENT_CURRENCY) return roundPaymentAmount(value, currency)
  return roundPaymentAmount(value * rate, currency)
}

function formatSelectedPaymentAmount(value: number): string {
  return formatPaymentAmount(value, selectedCurrency.value, localeCode.value)
}

function formatSelectedSubscriptionPaymentAmount(value: number): string {
  return formatSelectedPaymentAmount(subscriptionPaymentAmountForCurrency(value, selectedCurrency.value))
}

// 充值优惠：阈值按输入金额命中；赠金模式按到账基数（输入 × 倍率）加赠送，折扣模式按百分比减实付。
// 与后端 quoteRechargeBonus 一致；渠道限额、手续费、实付都按折后基数（payBaseAmount）计算，提交仍发送输入金额。
const bonusQuote = computed(() => quoteRechargeBonus(rechargeBonusTiers.value, validAmount.value, {
  multiplier: balanceRechargeMultiplier.value,
  mode: rechargeBonusMode.value,
  currencyDigits: currencyFractionDigits(selectedCurrency.value),
}))
const payBaseAmount = computed(() => bonusQuote.value.payBase)
const discountAmount = computed(() => roundPaymentAmount(validAmount.value - payBaseAmount.value, selectedCurrency.value))
const creditedAmount = computed(() => bonusQuote.value.credited)
const showBonusRow = computed(() => bonusQuote.value.mode !== 'discount' && bonusQuote.value.bonus > 0)
const showCreditedBalance = computed(() => balanceRechargeMultiplier.value !== 1 || bonusQuote.value.percent > 0)

const methodOptions = computed<PaymentMethodOption[]>(() =>
  enabledMethods.value.map((type) => {
    const ml = visibleMethods.value[type]
    return {
      type,
      display_name: ml?.display_name,
      fee_rate: ml?.fee_rate ?? 0,
      available: ml?.available !== false && amountFitsMethod(payBaseAmount.value, type),
    }
  })
)

const feeRate = computed(() => checkout.value?.recharge_fee_rate ?? 0)
const feeAmount = computed(() =>
  feeRate.value > 0 && payBaseAmount.value > 0
    ? Math.ceil(((payBaseAmount.value * feeRate.value) / 100) * 100) / 100
    : 0
)
const totalAmount = computed(() =>
  feeRate.value > 0 && payBaseAmount.value > 0
    ? Math.round((payBaseAmount.value + feeAmount.value) * 100) / 100
    : payBaseAmount.value
)
const showActualPay = computed(() => feeRate.value > 0 || discountAmount.value > 0)

const amountError = computed(() => {
  if (validAmount.value <= 0) return ''
  // No method can handle this amount
  if (!enabledMethods.value.some((m) => amountFitsMethod(payBaseAmount.value, m))) {
    return t('payment.amountNoMethod')
  }
  // Selected method can't handle this amount (but others can)
  const ml = selectedLimit.value
  if (ml) {
    if (ml.single_min > 0 && payBaseAmount.value < ml.single_min) return t('payment.amountTooLow', { min: formatSelectedPaymentAmount(ml.single_min) })
    if (ml.single_max > 0 && payBaseAmount.value > ml.single_max) return t('payment.amountTooHigh', { max: formatSelectedPaymentAmount(ml.single_max) })
  }
  return ''
})

const canSubmit = computed(() =>
  validAmount.value > 0
    && amountFitsMethod(payBaseAmount.value, selectedMethod.value)
    && selectedLimit.value?.available !== false
)

const subPaymentAmount = computed(() => {
  const price = selectedPlan.value?.price ?? 0
  return subscriptionPaymentAmountForCurrency(price, selectedCurrency.value)
})

/** 余额支付不收手续费 */
const subFeeRate = computed(() => (balancePricing.value ? 0 : feeRate.value))

const subFeeAmount = computed(() => {
  if (subFeeRate.value <= 0 || subPaymentAmount.value <= 0) return 0
  return ceilPaymentAmount((subPaymentAmount.value * subFeeRate.value) / 100, selectedCurrency.value)
})

const subTotalAmount = computed(() => {
  if (subFeeRate.value <= 0 || subPaymentAmount.value <= 0) return subPaymentAmount.value
  return roundPaymentAmount(subPaymentAmount.value + subFeeAmount.value, selectedCurrency.value)
})

function subscriptionTotalAmountForCurrency(value: number, currency: string): number {
  const paymentAmount = subscriptionPaymentAmountForCurrency(value, currency)
  if (feeRate.value <= 0 || paymentAmount <= 0) return paymentAmount
  const fee = ceilPaymentAmount((paymentAmount * feeRate.value) / 100, currency)
  return roundPaymentAmount(paymentAmount + fee, currency)
}

// Subscription-specific: method options based on gateway pay amount
const subMethodOptions = computed<PaymentMethodOption[]>(() => {
  const price = selectedPlan.value?.price ?? 0
  const options: PaymentMethodOption[] = enabledMethods.value.map((type) => {
    const ml = visibleMethods.value[type]
    const currency = normalizePaymentCurrency(ml?.currency)
    return {
      type,
      display_name: ml?.display_name,
      fee_rate: ml?.fee_rate ?? 0,
      // 用券报价模式下，当前支付方式的限额按服务端报价实付判断；其他方式仍按原价估算
      available: ml?.available !== false && amountFitsMethod(
        type === selectedMethod.value && activeQuote.value ? activeQuote.value.pay_amount : subscriptionTotalAmountForCurrency(price, currency),
        type,
      ),
    }
  })
  if (balanceOffered.value) {
    options.push({ type: BALANCE_PAYMENT_METHOD, fee_rate: 0, available: balanceSufficient.value })
  }
  return options
})

// 余额应付：用券后、不含手续费；不受网关限额约束
const balanceDue = computed(() => {
  const currency = normalizePaymentCurrency(balanceCurrency.value)
  const quote = couponQuoteMode.value ? subscriptionQuote.value : null
  if (quote && normalizePaymentCurrency(quote.currency) === currency) {
    return roundPaymentAmount(quote.original_amount - quote.discount_amount, currency)
  }
  return subscriptionPaymentAmountForCurrency(selectedPlan.value?.price ?? 0, currency)
})
const balanceSufficient = computed(() => userBalance.value >= balanceDue.value)

function formatBalancePayAmount(value: number): string {
  return formatPaymentAmount(value, balanceCurrency.value, localeCode.value)
}

/** 网关默认方式（按固定展示顺序取第一个） */
function defaultGatewayMethod(): string {
  const order: readonly string[] = METHOD_ORDER
  const rank = (type: string) => (order.indexOf(type) === -1 ? 999 : order.indexOf(type))
  return [...enabledMethods.value].sort((a, b) => rank(a) - rank(b))[0] ?? ''
}

// 离开确认步骤、余额归零或余额不足时，回到网关方式（没有网关方式时保留选项、按钮置灰）
watch(() => selectedMethod.value === BALANCE_PAYMENT_METHOD
  && (!balanceOffered.value || (!balanceSufficient.value && enabledMethods.value.length > 0)),
(invalid) => {
  if (invalid) selectedMethod.value = defaultGatewayMethod()
})

const canSubmitSubscription = computed(() => {
  if (selectedPlan.value === null) return false
  if (balanceSelected.value) {
    return balanceSufficient.value && (!couponQuoteMode.value || (!quotePending.value && !!activeQuote.value))
  }
  if (selectedLimit.value?.available === false) return false
  if (couponQuoteMode.value) {
    return !quotePending.value && !!activeQuote.value && amountFitsMethod(activeQuote.value.pay_amount, selectedMethod.value)
  }
  return amountFitsMethod(subTotalAmount.value, selectedMethod.value)
})

// ==================== 订阅减免券 ====================
// 有可用券时，确认页的所有金额（原价划线、抵扣、手续费、实付、按钮金额、当前方式限额）都取自
// POST /payment/subscription-quote（与随后同参数下单的 pay_amount 一致），前端不复刻计价。
// 无可用券时保持原有本地计算流程不变。
const QUOTE_DEBOUNCE_MS = 200
const COUPON_ERROR_REASONS: readonly string[] = ['COUPON_INVALID', 'COUPON_LIMIT_EXCEEDED', 'COUPON_NOT_APPLICABLE']
const availableCoupons = ref<AvailableCoupon[]>([])
const maxCouponsPerOrder = ref(0)
const selectedCouponIds = ref<number[]>([])
// 报价失败 → 回落到不用券（原价流程），直到用户重新勾选券或切换套餐/支付方式
const couponQuoteSuspended = ref(false)
const subscriptionQuote = ref<(SubscriptionQuote & { key: string }) | null>(null)
const quoteLoading = ref(false)
const quoteError = ref('')
const couponNotice = ref('')
const lastOrderDiscount = ref<{ amount: number; currency: string } | null>(null)
let couponLoadSeq = 0
let quoteSeq = 0
let quoteTimer: ReturnType<typeof setTimeout> | null = null

const showCouponSection = computed(() => !!selectedPlan.value && availableCoupons.value.length > 0)
const couponQuoteMode = computed(() => showCouponSection.value && !couponQuoteSuspended.value)
const sortedSelectedCouponIds = computed(() => [...selectedCouponIds.value].sort((a, b) => a - b))
const currentQuoteKey = computed(() => selectedPlan.value
  ? `${selectedPlan.value.id}|${selectedMethod.value}|${sortedSelectedCouponIds.value.join(',')}`
  : '')
const activeQuote = computed(() => (couponQuoteMode.value && subscriptionQuote.value?.key === currentQuoteKey.value
  ? subscriptionQuote.value
  : null))
const quotePending = computed(() => couponQuoteMode.value && (quoteLoading.value || !activeQuote.value))
// 重新报价期间保留上一次报价（半透明 + 加载提示），按钮禁用直到新报价返回
// 余额与网关的报价（手续费）不同，不能互相顶替展示
const displayQuote = computed(() => {
  if (!couponQuoteMode.value) return null
  if (activeQuote.value) return activeQuote.value
  const previous = subscriptionQuote.value
  if (!previous) return null
  const previousIsBalance = previous.key.split('|')[1] === BALANCE_PAYMENT_METHOD
  return previousIsBalance === balancePricing.value ? previous : null
})

function formatQuoteAmount(value: number): string {
  return formatPaymentAmount(value, displayQuote.value?.currency, localeCode.value)
}

const subscriptionHeaderPriceText = computed(() => {
  if (displayQuote.value) return formatQuoteAmount(displayQuote.value.original_amount)
  return formatSelectedSubscriptionPaymentAmount(selectedPlan.value?.price ?? 0)
})

const subscriptionButtonAmountText = computed(() => {
  if (couponQuoteMode.value) return displayQuote.value ? formatQuoteAmount(displayQuote.value.pay_amount) : ''
  return formatSelectedPaymentAmount(subTotalAmount.value)
})

function formatCouponDate(value: string): string {
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

function isCouponSelected(id: number): boolean {
  return selectedCouponIds.value.includes(id)
}

function isCouponDisabled(id: number): boolean {
  return !isCouponSelected(id) && selectedCouponIds.value.length >= maxCouponsPerOrder.value
}

function toggleCoupon(id: number, checked: boolean) {
  couponNotice.value = ''
  if (!checked) {
    selectedCouponIds.value = selectedCouponIds.value.filter((x) => x !== id)
    return
  }
  if (isCouponSelected(id) || selectedCouponIds.value.length >= maxCouponsPerOrder.value) return
  selectedCouponIds.value = [...selectedCouponIds.value, id]
  couponQuoteSuspended.value = false
  quoteError.value = ''
}

/** 默认勾选最早到期的券，最多 max 张 */
function applyDefaultCouponSelection() {
  selectedCouponIds.value = availableCoupons.value.slice(0, maxCouponsPerOrder.value).map((c) => c.id)
  couponQuoteSuspended.value = false
  quoteError.value = ''
}

function clearCoupons() {
  couponLoadSeq++
  quoteSeq++
  if (quoteTimer) clearTimeout(quoteTimer)
  quoteTimer = null
  availableCoupons.value = []
  selectedCouponIds.value = []
  subscriptionQuote.value = null
  quoteLoading.value = false
  quoteError.value = ''
  couponQuoteSuspended.value = false
}

async function loadAvailableCoupons(): Promise<void> {
  const seq = ++couponLoadSeq
  let items: AvailableCoupon[] = []
  let max = 0
  try {
    const res = await referralAPI.listAvailableCoupons()
    items = [...(res?.items || [])].sort((a, b) =>
      (Date.parse(a.expires_at) - Date.parse(b.expires_at)) || (a.id - b.id))
    max = Math.max(0, Math.floor(Number(res?.max_coupons_per_order) || 0))
  } catch {
    // 取券失败按「无可用券」处理，确认页走原流程
    items = []
  }
  if (seq !== couponLoadSeq) return
  availableCoupons.value = max > 0 ? items : []
  maxCouponsPerOrder.value = max
  subscriptionQuote.value = null
  applyDefaultCouponSelection()
  scheduleQuote()
}

function couponErrorMessage(err: unknown): string {
  const reason = extractApiErrorCode(err)
  if (!reason || !COUPON_ERROR_REASONS.includes(reason)) return ''
  return t(`referral.purchase.errors.${reason}`, (extractApiErrorMetadata(err) ?? {}) as Record<string, unknown>)
}

function scheduleQuote() {
  if (quoteTimer) clearTimeout(quoteTimer)
  quoteTimer = null
  quoteSeq++ // 作废尚未返回的旧报价
  if (!couponQuoteMode.value || !selectedPlan.value || !selectedMethod.value
    || subscriptionQuote.value?.key === currentQuoteKey.value) {
    quoteLoading.value = false
    return
  }
  quoteLoading.value = true
  quoteTimer = setTimeout(() => {
    quoteTimer = null
    void runQuote()
  }, QUOTE_DEBOUNCE_MS)
}

async function runQuote() {
  const plan = selectedPlan.value
  if (!plan || !couponQuoteMode.value) return
  const key = currentQuoteKey.value
  const seq = ++quoteSeq
  const paymentType = normalizeVisibleMethod(selectedMethod.value) || selectedMethod.value
  try {
    const res = await paymentAPI.quoteSubscription({
      plan_id: plan.id,
      payment_type: paymentType,
      coupon_ids: sortedSelectedCouponIds.value,
    })
    if (seq !== quoteSeq) return
    subscriptionQuote.value = { ...res.data, key }
    quoteError.value = ''
  } catch (err: unknown) {
    if (seq !== quoteSeq) return
    quoteError.value = couponErrorMessage(err)
      || extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('referral.purchase.quoteFailed')))
    subscriptionQuote.value = null
    selectedCouponIds.value = []
    couponQuoteSuspended.value = true
  } finally {
    if (seq === quoteSeq) quoteLoading.value = false
  }
}

watch(() => selectedPlan.value?.id ?? null, (id) => {
  couponNotice.value = ''
  clearCoupons()
  if (id !== null) void loadAvailableCoupons()
})

// 切换支付方式时，若之前因报价失败回落到原价，恢复默认选券再报价一次
watch(selectedMethod, () => {
  if (couponQuoteSuspended.value && availableCoupons.value.length > 0) applyDefaultCouponSelection()
})

watch([couponQuoteMode, currentQuoteKey], () => scheduleQuote())

onBeforeUnmount(() => {
  if (quoteTimer) clearTimeout(quoteTimer)
})

// Auto-switch to first available method when current selection can't handle the amount
watch(() => [payBaseAmount.value, selectedMethod.value] as const, ([amt, method]) => {
  if (method === BALANCE_PAYMENT_METHOD || amt <= 0 || amountFitsMethod(amt, method)) return
  const available = enabledMethods.value.find((m) => amountFitsMethod(amt, m))
  if (available) selectedMethod.value = available
})

// Payment button class: follows selected payment method color
const paymentButtonClass = computed(() => {
  const m = selectedMethod.value
  if (!m) return 'btn-primary'
  if (isBuiltInAlipayMethod(m)) return 'btn-alipay'
  if (isBuiltInWxpayMethod(m)) return 'btn-wxpay'
  if (m === 'stripe') return 'btn-stripe'
  if (m === 'airwallex') return 'btn-airwallex'
  return 'btn-primary'
})

// Subscription confirm: platform accent colors (clean card, no gradient)
const planBadgeClass = computed(() => platformBadgeClass(selectedPlan.value?.group_platform || ''))
const planTextClass = computed(() => platformTextClass(selectedPlan.value?.group_platform || ''))

// Renewal modal state
const showRenewalModal = ref(false)
const renewGroupId = ref<number | null>(null)
const renewalPlans = computed(() => {
  if (renewGroupId.value == null) return []
  return checkout.value.plans.filter(p => p.group_id === renewGroupId.value)
})

const planValiditySuffix = computed(() => {
  if (!selectedPlan.value) return ''
  return validitySuffixOf(selectedPlan.value, t)
})

function planHasPeakRate(plan: SubscriptionPlan): boolean {
  return hasPeakRate(plan)
}

function planPeakRateLabel(plan: SubscriptionPlan): string {
  return formatPeakRateWindow(plan, serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset))
}

function findPlanByQuery(plans: SubscriptionPlan[], raw: unknown): SubscriptionPlan | null {
  const value = Array.isArray(raw) ? raw[0] : raw
  if (typeof value !== 'string' || !/^\d+$/.test(value)) return null
  const id = Number(value)
  return plans.find(plan => plan.id === id) ?? null
}

function selectPlan(plan: SubscriptionPlan) {
  selectedPlan.value = plan
  renewTarget.value = singleSeatFor(plan)
  errorMessage.value = ''
}

function selectPlanFromModal(plan: SubscriptionPlan) {
  showRenewalModal.value = false
  renewGroupId.value = null
  selectedPlan.value = plan
  renewTarget.value = singleSeatFor(plan)
  errorMessage.value = ''
}

function closeRenewalModal() {
  showRenewalModal.value = false
  renewGroupId.value = null
}

async function handleSubmitRecharge() {
  if (!canSubmit.value || submitting.value) return
  await createOrder(validAmount.value, 'balance')
}

async function confirmSubscribe() {
  if (!selectedPlan.value || submitting.value) return
  if (!canSubmitSubscription.value) return
  const couponIds = couponQuoteMode.value ? sortedSelectedCouponIds.value : []
  if (balanceSelected.value) {
    await payWithBalance(selectedPlan.value, couponIds)
    return
  }
  await createOrder(selectedPlan.value.price, 'subscription', selectedPlan.value.id, { couponIds })
}

/** 余额支付：下单即扣款，没有网关步骤（不开窗口、不写恢复快照、不展示二维码） */
async function payWithBalance(plan: SubscriptionPlan, couponIds: number[]) {
  submitting.value = true
  errorMessage.value = ''
  errorHintMessage.value = ''
  const due = balanceDue.value
  const renewSubscriptionId = renewTarget.value?.seat.subscription_id
  const idempotencyKey = balanceIdempotencyKey(JSON.stringify([user.value?.id, plan.id, couponIds, renewSubscriptionId]))
  try {
    const payload = buildCreateOrderPayload({
      amount: plan.price,
      paymentType: BALANCE_PAYMENT_METHOD,
      orderType: 'subscription',
      planId: plan.id,
      renewSubscriptionId,
      couponIds,
      isMobile: isMobileDevice(),
      isWechatBrowser: false,
    })
    const result = await submitUntilAnswered(() => paymentStore.createOrder(payload, { idempotencyKey })) as CreateOrderResult
    // 无论是否已开通完成，款已扣：本次尝试结束
    clearBalanceAttempt()
    refreshUserQuietly()
    subscriptionStore.fetchActiveSubscriptions(true).catch(() => {})
    void reloadSeats()
    await router.push({
      path: '/payment/result',
      query: {
        order_id: String(result.order_id),
        out_trade_no: result.out_trade_no || undefined,
        payment_type: BALANCE_PAYMENT_METHOD,
      },
    })
  } catch (err: unknown) {
    const definite = isDefiniteRejection(err)
    if (definite) clearBalanceAttempt()
    const couponMessage = couponErrorMessage(err)
    const reason = extractApiErrorCode(err)
    if (couponMessage) {
      errorMessage.value = couponMessage
      await loadAvailableCoupons()
      couponNotice.value = couponMessage
    } else if (reason === 'BALANCE_NOT_ENOUGH') {
      const metadata = extractApiErrorMetadata(err) ?? {}
      errorMessage.value = t('payment.balancePay.notEnoughDetail', {
        balance: formatBalancePayAmount(Number(metadata.balance ?? userBalance.value)),
        required: formatBalancePayAmount(Number(metadata.required ?? due)),
      })
      refreshUserQuietly()
    } else if (!definite) {
      errorMessage.value = t('payment.balancePay.unknownResult')
    } else {
      errorMessage.value = extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('payment.result.failed')))
    }
    appStore.showError(errorMessage.value)
  } finally {
    submitting.value = false
  }
}

function refreshUserQuietly() {
  Promise.resolve(authStore.refreshUser()).catch(() => {})
}

async function createOrder(orderAmount: number, orderType: OrderType, planId?: number, options: CreateOrderOptions = {}) {
  submitting.value = true
  errorMessage.value = ''
  errorHintMessage.value = ''
  const requestType = normalizeVisibleMethod(options.paymentType || selectedMethod.value) || options.paymentType || selectedMethod.value
  try {
    const payload = buildCreateOrderPayload({
      amount: orderAmount,
      paymentType: requestType,
      orderType,
      planId,
      renewSubscriptionId: renewTarget.value?.seat.subscription_id,
      couponIds: options.couponIds,
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isMobile: isMobileDevice(),
      isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
      forceQRCode: !!(checkout.value.alipay_force_qrcode && normalizeVisibleMethod(requestType) === 'alipay'),
      mobilePrecreateDeepLink: checkout.value.alipay_mobile_precreate_deep_link === true,
    })
    if (options.openid) {
      payload.openid = options.openid
    }
    if (options.wechatResumeToken) {
      payload.wechat_resume_token = options.wechatResumeToken
    }

    const result = await paymentStore.createOrder(payload) as CreateOrderResult & { resume_token?: string }
    // 以服务端返回的抵扣/实付为准展示
    const serverDiscount = Number(result.discount_amount ?? 0)
    lastOrderDiscount.value = orderType === 'subscription' && serverDiscount > 0
      ? { amount: serverDiscount, currency: result.currency || displayQuote.value?.currency || selectedCurrency.value }
      : null
    const openWindow = (url: string) => {
      const win = window.open(url, 'paymentPopup', getPaymentPopupFeatures())
      if (!win || win.closed) {
        window.location.href = url
      }
    }
    const visibleMethod = normalizeVisibleMethod(requestType) || requestType
    // When user clicks the dedicated Stripe button, leave method blank so the
    // landing page renders Stripe's full Payment Element (card/link/alipay/wxpay).
    const stripeMethod = visibleMethod === 'stripe'
      ? ''
      : visibleMethod === 'wxpay' ? 'wechat_pay' : 'alipay'
    const stripeRouteUrl = result.client_secret && visibleMethod !== 'airwallex'
      ? router.resolve({
        path: '/payment/stripe',
        query: {
          order_id: String(result.order_id),
          method: stripeMethod || undefined,
          resume_token: result.resume_token || undefined,
        },
      }).href
      : ''
    const airwallexRouteUrl = result.client_secret && result.intent_id
      ? router.resolve({
        path: '/payment/airwallex',
        query: {
          order_id: String(result.order_id),
          out_trade_no: result.out_trade_no || undefined,
          resume_token: result.resume_token || undefined,
        },
      }).href
      : ''
    const decision = decidePaymentLaunch(result, {
      visibleMethod,
      orderType,
      isMobile: isMobileDevice(),
      isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
      forceQRCode: !!(checkout.value.alipay_force_qrcode && visibleMethod === 'alipay'),
      mobilePrecreateDeepLink: checkout.value.alipay_mobile_precreate_deep_link === true,
      stripePopupUrl: stripeRouteUrl,
      stripeRouteUrl,
      airwallexRouteUrl,
    })

    if (decision.kind === 'wechat_oauth' && decision.oauth?.authorize_url) {
      saveWechatResumeCoupons(sessionStorageOrUndefined(), planId, orderType === 'subscription' ? options.couponIds : [])
      window.location.href = buildWechatOAuthAuthorizeUrl(decision.oauth.authorize_url, {
        paymentType: visibleMethod,
        orderType,
        planId,
        orderAmount,
      })
      return
    }

    if (decision.kind === 'unhandled') {
      applyScenarioError({ reason: 'UNHANDLED_PAYMENT_SCENARIO' }, visibleMethod)
      return
    }

    paymentState.value = decision.paymentState
    paymentPhase.value = 'paying'
    persistRecoverySnapshot(decision.recovery)

    if (decision.kind === 'stripe_popup') {
      openWindow(decision.paymentState.payUrl)
      return
    }
    if (decision.kind === 'stripe_route') {
      window.location.href = decision.paymentState.payUrl
      return
    }
    if (decision.kind === 'airwallex_route') {
      window.location.href = decision.paymentState.payUrl
      return
    }
    if (decision.kind === 'wechat_jsapi' && decision.jsapi) {
      // 带券订单：JSAPI 取消/失败后先取消本单释放券，再按需转扫码（同一组券）；取消失败则扫码不带券并提示。
      const orderCouponIds = options.couponIds?.length ? options.couponIds : (options.resumeCouponIds ?? [])
      const orderHasCoupons = serverDiscount > 0 || orderCouponIds.length > 0
      const releaseCouponsForFallback = async (): Promise<{ couponIds?: number[]; couponsDropped: boolean }> => {
        if (!orderHasCoupons) return { couponIds: options.couponIds, couponsDropped: false }
        const cancelled = await cancelOrderForCoupons(result.order_id)
        if (cancelled && orderCouponIds.length > 0) return { couponIds: orderCouponIds, couponsDropped: false }
        return { couponIds: [], couponsDropped: true }
      }
      try {
        const jsapiResult = await invokeWechatJsapiPayment(decision.jsapi as Record<string, unknown>)
        const errMsg = String(jsapiResult.err_msg || '').toLowerCase()
        if (errMsg.includes('cancel')) {
          if (orderHasCoupons) {
            await cancelOrderForCoupons(result.order_id)
          }
          appStore.showInfo(t('payment.qr.cancelled'))
          resetPayment()
        } else if (errMsg && !errMsg.includes('ok')) {
          resetPayment()
          const fallbackCoupons = await releaseCouponsForFallback()
          const fallbackApplied = await attemptMobileQrFallback(
            { reason: 'WECHAT_JSAPI_FAILED', message: errMsg },
            {
              orderAmount,
              orderType,
              planId,
              paymentType: visibleMethod,
              couponIds: fallbackCoupons.couponIds,
              couponsDropped: fallbackCoupons.couponsDropped,
              attempted: options.mobileQrFallbackAttempted === true,
            },
          )
          if (!fallbackApplied) {
            applyScenarioError({ reason: 'WECHAT_JSAPI_FAILED', message: errMsg }, visibleMethod)
          }
        } else {
          const resultState = { ...decision.paymentState }
          resetPayment()
          await redirectToPaymentResult(resultState)
        }
      } catch (err: unknown) {
        resetPayment()
        const fallbackCoupons = await releaseCouponsForFallback()
        const fallbackApplied = await attemptMobileQrFallback(err, {
          orderAmount,
          orderType,
          planId,
          paymentType: visibleMethod,
          couponIds: fallbackCoupons.couponIds,
          couponsDropped: fallbackCoupons.couponsDropped,
          attempted: options.mobileQrFallbackAttempted === true,
        })
        if (!fallbackApplied) {
          throw err
        }
      }
      return
    }
    if (decision.kind === 'redirect_waiting' && decision.paymentState.payUrl) {
      if (isMobileDevice()) {
        window.location.href = decision.paymentState.payUrl
        return
      }
      openWindow(decision.paymentState.payUrl)
    }
  } catch (err: unknown) {
    const apiErr = err as Record<string, unknown>
    const couponMessage = orderType === 'subscription' ? couponErrorMessage(err) : ''
    if (couponMessage) {
      // 券在报价后被占用/到期/规则变化：刷新可用券并重新报价，提示用户确认后再下单
      errorMessage.value = couponMessage
      errorHintMessage.value = ''
      await loadAvailableCoupons()
      couponNotice.value = couponMessage
      appStore.showError(couponMessage)
      return
    }
    if (apiErr.reason === 'TOO_MANY_PENDING') {
      const metadata = apiErr.metadata as Record<string, unknown> | undefined
      errorMessage.value = t('payment.errors.tooManyPending', { max: metadata?.max || '' })
      errorHintMessage.value = ''
    } else if (apiErr.reason === 'CANCEL_RATE_LIMITED') {
      errorMessage.value = t('payment.errors.cancelRateLimited')
      errorHintMessage.value = ''
    } else if (await attemptMobileQrFallback(err, {
      orderAmount,
      orderType,
      planId,
      paymentType: requestType,
      couponIds: options.couponIds,
      attempted: options.mobileQrFallbackAttempted === true,
    })) {
      return
    } else {
      const handled = applyScenarioError(
        err,
        normalizeVisibleMethod(options.paymentType || selectedMethod.value) || selectedMethod.value,
      )
      if (!handled) {
        errorMessage.value = extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('payment.result.failed')))
        errorHintMessage.value = ''
      }
      if (handled) {
        return
      }
    }
    appStore.showError(buildPaymentErrorToastMessage(errorMessage.value, errorHintMessage.value))
  } finally {
    submitting.value = false
  }
}

interface MobileQrFallbackContext {
  orderAmount: number
  orderType: OrderType
  planId?: number
  paymentType: string
  couponIds?: number[]
  /** 原单的券未能释放，本次扫码不带券（成功后提示用户） */
  couponsDropped?: boolean
  attempted: boolean
}

function shouldFallbackToDesktopQr(err: unknown, paymentMethod: string, attempted: boolean): boolean {
  if (attempted || !isMobileDevice()) {
    return false
  }

  const normalizedMethod = normalizeVisibleMethod(paymentMethod) || paymentMethod
  const reason = typeof err === 'object' && err && 'reason' in err && typeof err.reason === 'string'
    ? err.reason
    : ''
  const message = err instanceof Error
    ? err.message
    : (typeof err === 'object' && err && 'message' in err && typeof err.message === 'string'
      ? err.message
      : '')
  const normalizedMessage = message.toLowerCase()

  if (normalizedMethod === 'wxpay') {
    return reason === 'WECHAT_H5_NOT_AUTHORIZED'
      || reason === 'WECHAT_PAYMENT_MP_NOT_CONFIGURED'
      || reason === 'WECHAT_JSAPI_FAILED'
      || reason === 'PAYMENT_GATEWAY_ERROR'
      || reason === 'UNHANDLED_PAYMENT_SCENARIO'
      || normalizedMessage.includes('weixinjsbridge is unavailable')
      || normalizedMessage.includes('wechat_jsapi_unavailable')
  }

  if (normalizedMethod === 'alipay') {
    return reason === 'PAYMENT_GATEWAY_ERROR' || reason === 'UNHANDLED_PAYMENT_SCENARIO'
  }

  return false
}

async function attemptMobileQrFallback(err: unknown, context: MobileQrFallbackContext): Promise<boolean> {
  if (!shouldFallbackToDesktopQr(err, context.paymentType, context.attempted)) {
    return false
  }

  try {
    const visibleMethod = normalizeVisibleMethod(context.paymentType) || context.paymentType
    const payload = buildCreateOrderPayload({
      amount: context.orderAmount,
      paymentType: visibleMethod,
      orderType: context.orderType,
      planId: context.planId,
      renewSubscriptionId: renewTarget.value?.seat.subscription_id,
      couponIds: context.couponIds,
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isMobile: false,
      isWechatBrowser: false,
    })
    const result = await paymentStore.createOrder(payload) as CreateOrderResult & { resume_token?: string }
    const stripeMethod = visibleMethod === 'wxpay' ? 'wechat_pay' : 'alipay'
    const stripeRouteUrl = result.client_secret
      ? router.resolve({
        path: '/payment/stripe',
        query: {
          order_id: String(result.order_id),
          method: stripeMethod,
          resume_token: result.resume_token || undefined,
        },
      }).href
      : ''
    const decision = decidePaymentLaunch(result, {
      visibleMethod,
      orderType: context.orderType,
      isMobile: false,
      isWechatBrowser: false,
      stripePopupUrl: stripeRouteUrl,
      stripeRouteUrl,
    })

    if (decision.kind !== 'qr_waiting' || !decision.paymentState.qrCode) {
      return false
    }

    errorMessage.value = ''
    errorHintMessage.value = ''
    paymentState.value = decision.paymentState
    paymentPhase.value = 'paying'
    persistRecoverySnapshot(decision.recovery)
    appStore.showWarning(t('payment.errors.mobilePaymentFallbackToQr'))
    if (context.couponsDropped) {
      appStore.showWarning(t('referral.purchase.fallbackWithoutCoupons'))
    }
    return true
  } catch (fallbackErr: unknown) {
    // 原单已取消但网关未确认关单时，券仍预占在原单上（到期后释放）：改为不带券扫码并提示。
    if (context.couponIds?.length && couponErrorMessage(fallbackErr)) {
      return attemptMobileQrFallback(err, { ...context, couponIds: [], couponsDropped: true })
    }
    return false
  }
}

function applyScenarioError(err: unknown, paymentMethod: string): boolean {
  const descriptor = describePaymentScenarioError(err, {
    paymentMethod,
    isMobile: isMobileDevice(),
    isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
  })
  if (!descriptor) {
    errorMessage.value = ''
    errorHintMessage.value = ''
    return false
  }
  errorMessage.value = t(descriptor.messageKey)
  errorHintMessage.value = descriptor.hintKey ? t(descriptor.hintKey) : ''
  appStore.showError(buildPaymentErrorToastMessage(errorMessage.value, errorHintMessage.value))
  return true
}

async function resumeWechatPaymentFromQuery() {
  const resume = parseWechatResumeRoute(route.query, checkout.value.plans, validAmount.value)
  if (!resume) {
    return
  }

  selectedMethod.value = resume.paymentType
  if (resume.orderType === 'balance' && resume.orderAmount > 0) {
    amount.value = resume.orderAmount
  }
  if (resume.orderType === 'subscription' && resume.planId) {
    selectedPlan.value = checkout.value.plans.find(plan => plan.id === resume.planId) ?? null
  }

  await router.replace({ path: route.path, query: stripWechatResumeQuery(route.query) })

  if (resume.wechatResumeToken) {
    await createOrder(0, resume.orderType, resume.planId, {
      wechatResumeToken: resume.wechatResumeToken,
      paymentType: resume.paymentType,
      isResume: true,
      resumeCouponIds: resume.orderType === 'subscription'
        ? takeWechatResumeCoupons(sessionStorageOrUndefined(), resume.planId)
        : [],
    })
    return
  }

  if (resume.orderAmount > 0 && resume.openid) {
    await createOrder(resume.orderAmount, resume.orderType, resume.planId, {
      openid: resume.openid,
      paymentType: resume.paymentType,
      isResume: true,
    })
  }
}

onMounted(async () => {
  try {
    const res = await paymentAPI.getCheckoutInfo()
    checkout.value = res.data
    if (enabledMethods.value.length) {
      const order: readonly string[] = METHOD_ORDER
      const sorted = [...enabledMethods.value].sort((a, b) => {
        const ai = order.indexOf(a)
        const bi = order.indexOf(b)
        return (ai === -1 ? 999 : ai) - (bi === -1 ? 999 : bi)
      })
      selectedMethod.value = sorted[0]
    }
    if (typeof window !== 'undefined') {
      if (hasWechatResumeQuery(route.query)) {
        removeRecoverySnapshot()
      }
      const routeResumeToken = typeof route.query.resume_token === 'string'
        ? route.query.resume_token
        : typeof route.query.wechat_resume_token === 'string'
          ? route.query.wechat_resume_token
          : undefined
      const restored = readPaymentRecoverySnapshot(
        window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY),
        { resumeToken: routeResumeToken },
      )
      if (restored) {
        paymentState.value = restored
        paymentPhase.value = 'paying'
        const restoredMethod = normalizeVisibleMethod(restored.paymentType)
          || (visibleMethods.value[restored.paymentType] ? restored.paymentType : '')
        if (restoredMethod) {
          selectedMethod.value = restoredMethod
        }
      } else {
        removeRecoverySnapshot()
      }
    }
    await resumeWechatPaymentFromQuery()
    // balance_disabled → the tabs watcher above moves activeTab to the subscription tab (when enabled).
    // Handle renewal navigation: ?tab=subscription&group=123 (ignored when subscriptions are disabled)
    if (route.query.tab === 'subscription' && subscriptionEnabled.value) {
      activeTab.value = 'subscription'
      // Landing-page deep link: ?tab=subscription&plan=<id> preselects that plan.
      const deepLinkedPlan = findPlanByQuery(checkout.value.plans, route.query.plan)
      if (deepLinkedPlan) {
        selectPlan(deepLinkedPlan)
      } else if (route.query.group) {
        const groupId = Number(route.query.group)
        const groupPlans = checkout.value.plans.filter(p => p.group_id === groupId)
        if (groupPlans.length === 1) {
          selectedPlan.value = groupPlans[0]
        } else if (groupPlans.length > 1) {
          renewGroupId.value = groupId
          showRenewalModal.value = true
        } else {
          // 「我的订阅」续费入口带的是专属席位分组：找到该席位与同档位套餐，直接进入续费确认
          const seat = seats.value.find(s => s.seat.group_id === groupId)
          if (seat) renewSeat(seat)
        }
      }
    }
  } catch (err: unknown) { appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))) }
  finally { loading.value = false }
  // Fetch active subscriptions (uses cache, non-blocking); skipped when the subscription feature is off
  if (subscriptionEnabled.value) {
    subscriptionStore.fetchActiveSubscriptions().catch(() => {})
  }
})
</script>
