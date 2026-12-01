// KHABAVAR — typed API client.
//
// Every request goes through one place so the base URL, error envelope and JSON shape
// are handled consistently. The API returns snake_case JSON (the contract's convention)
// and amounts in IRR; toman conversion belongs to the presentation layer only
// (ADR-DATA-001), which is why formatToman lives here and nowhere else.

const BASE = import.meta.env.VITE_API_BASE ?? '/api/v1'
// API_ORIGIN is the scheme+host of the API, used for the OIDC endpoints that live at the root
// (/oauth/*) rather than under /api/v1.
const API_ORIGIN = (() => {
  try {
    return new URL(BASE, window.location.origin).origin
  } catch {
    return window.location.origin
  }
})()

export type Product = {
  id: string
  title: string
  slug: string
  short_description?: string
  description?: string
  sleep_relevance?: string
  status: string
  variants?: Variant[]
}

export type Variant = {
  id: string
  product_id: string
  sku: string
  status: string
}

export type Article = {
  id: string
  title: string
  slug: string
  summary?: string
  body?: string
  language?: string
  source_type?: string
  status: string
  published_at?: string
  created_at?: string
  updated_at?: string
}

export type Topic = { id: string; name: string; slug: string; sort_order: number }

export type SearchHit = {
  type: 'product' | 'article'
  id: string
  title: string
  slug: string
  snippet?: string
}

export type Page<T> = { items: T[]; page: { page: number; page_size: number; total: number; total_pages: number } }

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message)
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  // init.headers must be MERGED, not spread over the defaults: spreading `...init` after the
  // headers object replaced them wholesale, so a caller passing one header silently lost
  // Content-Type and Accept.
  const res = await fetch(`${BASE}${path}`, {
    ...init,
    headers: {
      Accept: 'application/json',
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...((init?.headers as Record<string, string> | undefined) ?? {}),
    },
  })
  if (!res.ok) {
    let code = 'http_error'
    let message = `request failed (${res.status})`
    try {
      const body = (await res.json()) as { error?: string; code?: string }
      if (body.error) message = body.error
      if (body.code) code = body.code
    } catch {
      /* non-JSON error body */
    }
    throw new ApiError(res.status, code, message)
  }
  return (await res.json()) as T
}

// ── catalogue ──
export type CategoryNode = {
  id: string
  name: string
  slug: string
  parent_id?: string
  sort_order?: number
  status?: string
  children?: CategoryNode[]
}

export async function listCategories() {
  return request<{ data: CategoryNode[] }>('/categories')
}

export async function listProductsByCategory(categoryId: string, page = 1, pageSize = 20) {
  return request<{ data: Product[]; total: number; page: number; page_size: number }>(
    `/categories/${encodeURIComponent(categoryId)}/products?page=${page}&page_size=${pageSize}`,
  )
}

export async function getProduct(id: string) {
  return request<{ data: Product }>(`/products/${encodeURIComponent(id)}`)
}

export type ProductSort = 'relevance' | 'newest' | 'price_asc' | 'price_desc'

export type ProductQuery = {
  q?: string
  categorySlug?: string
  brandSlug?: string
  sort?: ProductSort
  page?: number
  pageSize?: number
}

// The endpoint accepts category_slug, brand_slug and sort; the storefront used to send only q, so
// a customer could search but not narrow. Building the query here keeps the filter vocabulary in
// one place instead of scattered across screens.
export async function searchProducts(opts: ProductQuery | string = {}) {
  const o: ProductQuery = typeof opts === 'string' ? { q: opts } : opts
  const params = new URLSearchParams()
  if (o.q) params.set('q', o.q)
  if (o.categorySlug) params.set('category_slug', o.categorySlug)
  if (o.brandSlug) params.set('brand_slug', o.brandSlug)
  if (o.sort) params.set('sort', o.sort)
  params.set('page', String(o.page ?? 1))
  params.set('page_size', String(o.pageSize ?? 20))
  return request<{ data: { product: Product; snippet: string }[]; total: number }>(
    `/products/search?${params.toString()}`,
  )
}

export type VariantPrice = {
  variant_id: string
  selling_price: number
  discount: number
  net_revenue: number
  currency: string
}

// Storefront price: the confidential cost/economics fields are never exposed here
// (R-05 §۲۴). A variant without an approved price answers 404, which the UI shows as
// "not for sale" rather than as an error.
export async function getVariantPrice(variantId: string) {
  return request<{ data: VariantPrice }>(`/variants/${encodeURIComponent(variantId)}/price`)
}

// ── orders ──
export type OrderItemInput = {
  product_id: string
  variant_id: string
  sku_snapshot: string
  title_snapshot: string
  quantity: number
  unit_price: number
  discount_amount: number
  tax_amount: number
  supply_type: 'OWNED_INVENTORY' | 'SUPPLIER_SOURCED'
}

export type OrderInput = {
  customer_id?: string
  guest_phone?: string
  order_number?: string
  currency?: string
  items: OrderItemInput[]
  shipping_address: Record<string, string>
  discount_total: number
  shipping_total: number
  tax_total: number
}

// createOrder is idempotent server-side: the same key returns the same order instead of
// creating a second one on a double click or a network retry.
export async function createOrder(input: OrderInput, idempotencyKey?: string) {
  const key = idempotencyKey ?? b64url(crypto.getRandomValues(new Uint8Array(18)))
  return request<{ id: string }>('/orders', {
    method: 'POST',
    body: JSON.stringify(input),
    headers: { 'Idempotency-Key': key },
  })
}

// createPaymentIntent opens a transaction at the gateway and returns the URL to send the
// customer to. Without the redirect the order exists and nobody is ever asked to pay.
export async function createPaymentIntent(orderID: string) {
  return request<{ id: string; redirect_url: string }>(
    `/orders/${encodeURIComponent(orderID)}/payment-intents`,
    { method: 'POST' },
  )
}

// A guest order is readable only by the phone that placed it (commerce.mayReadOrder). Without
// it the confirmation page answered 403 order_forbidden, so every guest checkout ended on a raw
// English error after the order had already been created.
export async function getOrderByNumber(number: string, phone = '') {
  const qs = phone ? `?phone=${encodeURIComponent(phone)}` : ''
  return request<{ id: string; order_number: string; status: string; grand_total: number; paid_total: number }>(
    `/orders/${encodeURIComponent(number)}${qs}`,
  )
}

// ── magazine ──
export async function listArticlesByTopic(topicId: string, page = 1, pageSize = 20) {
  return request<{ data: Article[]; total: number }>(
    `/articles?topic=${encodeURIComponent(topicId)}&page=${page}&page_size=${pageSize}`,
  )
}

export async function listArticles(page = 1, pageSize = 20) {
  return request<{ data: Article[]; total: number }>(`/articles?page=${page}&page_size=${pageSize}`)
}

export type RelatedProduct = {
  product_id: string
  title: string
  slug: string
  sales_pitch?: string
  relation_type: string
  relation_reason?: string
}

// The magazine's link to the shop: the published products an article is about.
export async function getArticleProducts(slug: string) {
  return request<{ data: RelatedProduct[] }>(`/magazine/articles/${encodeURIComponent(slug)}/products`)
}

export async function getArticle(slug: string) {
  return request<{ data: Article }>(`/articles/${encodeURIComponent(slug)}`)
}

// One topic by slug. The list endpoint is for the index; a deep link should not have to
// download the whole tree to render one heading.
export async function getTopicBySlug(slug: string) {
  return request<{ data: Topic }>(`/topics/${encodeURIComponent(slug)}`)
}

export async function listTopics() {
  return request<{ data: Topic[] }>('/topics')
}

// ── ecosystem ──
export async function unifiedSearch(q: string, page = 1, pageSize = 10) {
  return request<{ items: SearchHit[]; product_total: number; article_total: number }>(
    `/search?q=${encodeURIComponent(q)}&page=${page}&page_size=${pageSize}`,
  )
}

export async function navigation() {
  return request<{ items: { label: string; href: string; type: string }[] }>('/navigation')
}

// ── admin (staff) ─────────────────────────────────────────────────────────────
// Every admin call carries the Bearer token. The panel stores it in sessionStorage:
// the OIDC Authorization-Code + PKCE client is a later step, and until then the
// operator pastes a session token. The API enforces the permission per route, so a
// token without the code gets a 403 — the UI shows that verbatim.

const TOKEN_KEY = 'kh.admin.token'

export function adminToken(): string {
  return sessionStorage.getItem(TOKEN_KEY) ?? ''
}

export function setAdminToken(token: string) {
  if (token) sessionStorage.setItem(TOKEN_KEY, token)
  else sessionStorage.removeItem(TOKEN_KEY)
}

async function adminRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const token = adminToken()
  const res = await fetch(`${BASE}${path}`, {
    ...init,
    headers: {
      Accept: 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...(init?.headers as Record<string, string> | undefined),
    },
  })
  if (!res.ok) {
    let code = 'http_error'
    let message = res.status === 401 ? 'توکن نامعتبر یا منقضی است.' : res.status === 403 ? 'این عملیات به مجوز لازم نیاز دارد.' : `خطای ${res.status}`
    try {
      const body = (await res.json()) as { error?: string; code?: string }
      if (body.code) code = body.code
      if (body.error && res.status < 500) message = body.error
    } catch {
      /* non-JSON */
    }
    throw new ApiError(res.status, code, message)
  }
  return (await res.json()) as T
}

// Staff login: email + password against the identity unit, which answers an opaque
// session token. The token is what every /admin/* call sends as Bearer.
export async function adminLogin(email: string, password: string) {
  const res = await fetch(`${BASE}/auth/admin/login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ email, password }),
  })
  if (!res.ok) {
    const status = res.status
    const message =
      status === 401 ? 'ایمیل یا گذرواژه نادرست است.' : status === 403 ? 'این حساب فعال نیست.' : `خطای ${status}`
    throw new ApiError(status, 'login_failed', message)
  }
  const body = (await res.json()) as { access_token: string }
  setAdminToken(body.access_token)
  return body.access_token
}

// ── OIDC (Authorization Code + PKCE, cookie session) ─────────────────────────
// The authorize endpoint is reached by a full-page navigation, so it cannot carry an
// Authorization header; the staff login also sets an HttpOnly cookie scoped to /oauth.
// The verifier stays in sessionStorage and the code is useless without it.

// PKCE needs Web Crypto, and browsers only expose it in a secure context. On plain HTTP
// crypto.subtle is undefined and the digest throws — after the password login has already
// stored a token. That half-success is what put an error message next to a working session.
export function oidcAvailable(): boolean {
  return (
    typeof window !== 'undefined' &&
    window.isSecureContext === true &&
    typeof crypto !== 'undefined' &&
    typeof crypto.subtle !== 'undefined'
  )
}

const PKCE_KEY = 'kh.pkce'
export const ADMIN_CLIENT_ID = 'khabavar-admin'

function b64url(bytes: Uint8Array): string {
  let s = ''
  for (const b of bytes) s += String.fromCharCode(b)
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

export function adminRedirectURI(): string {
  // VITE_OIDC_REDIRECT overrides the callback so a static preview (which cannot serve
  // /auth/callback) can register a URL the API already trusts.
  return (import.meta.env.VITE_OIDC_REDIRECT as string | undefined) ?? `${window.location.origin}/auth/callback`
}

// beginOIDCLogin authenticates the staff member and returns the URL to navigate to.
export async function beginOIDCLogin(email: string, password: string): Promise<string | null> {
  await adminLogin(email, password) // sets the HttpOnly /oauth cookie and the session token
  // No secure context means no PKCE. Do not fail a login that already succeeded: the
  // session token from adminLogin is enough for every /admin/* call.
  if (!oidcAvailable()) return null
  const verifier = b64url(crypto.getRandomValues(new Uint8Array(32)))
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier))
  const state = b64url(crypto.getRandomValues(new Uint8Array(12)))
  sessionStorage.setItem(PKCE_KEY, JSON.stringify({ verifier, state }))
  const params = new URLSearchParams({
    client_id: ADMIN_CLIENT_ID,
    redirect_uri: adminRedirectURI(),
    response_type: 'code',
    scope: 'openid profile staff',
    code_challenge: b64url(new Uint8Array(digest)),
    code_challenge_method: 'S256',
    state,
  })
  // The authorize endpoint lives on the API origin, not on the app's. Returning a bare path
  // navigated the panel to its own host, where no such route exists — the customer saw a blank
  // 404 page ("it shows for a second and then goes white").
  return `${API_ORIGIN}/oauth/authorize?${params.toString()}`
}

// completeOIDCLogin exchanges ?code= for tokens when the callback lands. It does not
// touch history: the code is single-use and a minimal browser can hang on replaceState.
export async function completeOIDCLogin(): Promise<boolean> {
  const url = new URL(window.location.href)
  const code = url.searchParams.get('code')
  if (!code) return false

  // The code is single-use. Clear it before the exchange: leaving it in the URL meant a reload
  // re-ran the exchange with a consumed code, found no verifier, and reported "pkce_missing"
  // over a session that was working. replaceState is guarded because a minimal browser can
  // hang on it, and losing the URL cleanup is better than losing the login.
  try {
    url.searchParams.delete('code')
    url.searchParams.delete('state')
    window.history.replaceState({}, '', url.pathname + url.search + url.hash)
  } catch {
    /* the exchange below does not depend on the URL */
  }

  const raw = sessionStorage.getItem(PKCE_KEY)
  sessionStorage.removeItem(PKCE_KEY)
  if (!raw) {
    // No verifier but a token: the session is already usable, so this is not an error.
    if (adminToken()) return true
    throw new ApiError(400, 'pkce_missing', 'جریان ورود منقضی شده است؛ دوباره وارد شوید.')
  }
  const saved = JSON.parse(raw) as { verifier: string; state: string }
  if (url.searchParams.get('state') !== saved.state) {
    throw new ApiError(400, 'state_mismatch', 'پاسخ ورود با درخواست هم‌خوان نیست.')
  }
  const res = await fetch(`${API_ORIGIN}/oauth/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({
      grant_type: 'authorization_code',
      client_id: ADMIN_CLIENT_ID,
      code,
      redirect_uri: adminRedirectURI(),
      code_verifier: saved.verifier,
    }),
  })
  if (!res.ok) {
    if (adminToken()) return true
    throw new ApiError(res.status, 'oidc_token_failed', 'تبدیل کد به توکن ناموفق بود.')
  }
  const tokens = (await res.json()) as { access_token: string }
  setAdminToken(tokens.access_token)
  return true
}

export type AdminOrder = {
  id: string
  order_number: string
  status: string
  currency: string
  grand_total: number
  paid_total: number
  refunded_total: number
  guest_phone?: string
  created_at: string
}

export type AdminProductRow = {
  id: string
  title: string
  slug: string
  status: string
  sleep_relevance?: string
  spec_source?: string
  publish_gate_satisfied: boolean
  updated_at: string
}

export type StockRow = {
  variant_id: string
  sku: string
  warehouse_code: string
  on_hand_quantity: number
  reserved_quantity: number
  available_quantity: number
  updated_at: string
}

export type AuditRow = {
  id: string
  actor_type: string
  actor_id: string
  action: string
  entity_type: string
  entity_id: string
  new_values?: unknown
  created_at: string
}

export type RoleRow = { code: string; name: string; description: string; permissions: string[] }

// ── editorial ──
// The workflow is a state machine: each status admits a specific set of transitions. The panel
// mirrors it so a button that cannot succeed is not offered.

export type AdminArticle = {
  id: string
  title: string
  slug: string
  summary: string
  body: string
  language: string
  status: string
  published_at?: string | null
  created_at: string
  updated_at: string
}

export type AdminArticleDetail = {
  data: AdminArticle
  sources: { id: string; source_type: string; citation: string; url?: string }[]
  topics: { id: string; name: string; slug: string }[]
}

export type AdminTopic = { id: string; name: string; slug: string; status: string; sort_order: number }

export async function adminListArticles(status = '', page = 1, pageSize = 20) {
  return adminRequest<{ data: AdminArticle[]; total: number; page: number; page_size: number }>(
    `/admin/articles?status=${encodeURIComponent(status)}&page=${page}&page_size=${pageSize}`,
  )
}

export async function adminGetArticle(id: string) {
  return adminRequest<AdminArticleDetail>(`/admin/articles/${encodeURIComponent(id)}`)
}

export async function adminCreateArticle(body: {
  title: string
  slug: string
  summary?: string
  body: string
  language?: string
}) {
  return adminRequest<{ id?: string; data?: { id: string } }>('/admin/articles', {
    method: 'POST',
    body: JSON.stringify(body),
  })
}

export async function adminUpdateArticle(
  id: string,
  patch: { title?: string; slug?: string; summary?: string; body?: string; language?: string },
) {
  return adminRequest<unknown>(`/admin/articles/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(patch),
  })
}

// One call per transition. The set is the backend's state machine, not a guess.
export type ArticleAction = 'submit' | 'review' | 'approve' | 'schedule' | 'publish' | 'unpublish' | 'archive' | 'reject'

export async function adminArticleAction(id: string, action: ArticleAction, payload?: Record<string, unknown>) {
  return adminRequest<unknown>(`/admin/articles/${encodeURIComponent(id)}/${action}`, {
    method: 'POST',
    ...(payload ? { body: JSON.stringify(payload) } : {}),
  })
}

export async function adminListTopics() {
  return adminRequest<{ data: AdminTopic[] }>('/admin/topics')
}

export async function adminCreateTopic(body: { name: string; slug: string; parent_id?: string; status?: string }) {
  return adminRequest<{ id?: string }>('/admin/topics', {
    method: 'POST',
    body: JSON.stringify(body),
  })
}

export async function adminListOrders(status = '', page = 1, pageSize = 20) {
  return adminRequest<{ data: AdminOrder[]; total: number }>(
    `/admin/orders?status=${encodeURIComponent(status)}&page=${page}&page_size=${pageSize}`,
  )
}

export async function adminListProducts(status = '', q = '', page = 1, pageSize = 20) {
  return adminRequest<{ data: AdminProductRow[]; total: number }>(
    `/admin/products?status=${encodeURIComponent(status)}&q=${encodeURIComponent(q)}&page=${page}&page_size=${pageSize}`,
  )
}

export async function adminPublishProduct(id: string) {
  return adminRequest<{ status: string }>(`/admin/products/${encodeURIComponent(id)}/publish`, { method: 'POST' })
}

export async function adminPatchProduct(id: string, patch: Record<string, unknown>) {
  return adminRequest<AdminProductRow>(`/admin/products/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(patch),
  })
}

export type AdminVariant = { id: string; product_id: string; sku: string; status: string }
export type AdminProductDetail = AdminProductRow & {
  category_ids?: string[]
  short_description?: string
  description?: string
  spec_last_reviewed_at?: string
  variants?: AdminVariant[]
}

export async function adminGetProduct(id: string) {
  return adminRequest<AdminProductDetail>(`/admin/products/${encodeURIComponent(id)}`)
}

export async function adminCreateProduct(input: {
  title: string
  slug: string
  short_description?: string
  description?: string
}) {
  return adminRequest<{ id: string }>('/admin/products', { method: 'POST', body: JSON.stringify(input) })
}

export async function adminCreateVariant(input: { product_id: string; sku: string; status?: string }) {
  return adminRequest<{ id: string }>('/admin/variants', { method: 'POST', body: JSON.stringify(input) })
}

export type CostRecordInput = {
  supply_type: string
  purchase_cost: number
  inbound_freight?: number
  inspection_cost?: number
  packaging_cost?: number
  fulfillment_cost?: number
}

export async function adminCreateCostRecord(variantId: string, input: CostRecordInput) {
  return adminRequest<{ id: string }>(`/admin/variants/${encodeURIComponent(variantId)}/cost-records`, {
    method: 'POST',
    body: JSON.stringify(input),
  })
}

export type PriceRecordInput = { selling_price: number; currency?: string }

export async function adminCreatePriceRecord(variantId: string, input: PriceRecordInput) {
  return adminRequest<{ id: string; warning?: string }>(`/admin/variants/${encodeURIComponent(variantId)}/price-records`, {
    method: 'POST',
    body: JSON.stringify(input),
  })
}

// price_records has no status column: approval is expressed by approved_by (R-05 §۱۹).
export type AdminPriceRecord = {
  id: string
  selling_price: number
  currency: string
  approved_by?: string
  valid_from?: string
}

export async function adminListPriceRecords(variantId: string) {
  return adminRequest<{ data: AdminPriceRecord[] }>(`/admin/variants/${encodeURIComponent(variantId)}/price-records`)
}

export async function adminApprovePriceRecord(id: string) {
  return adminRequest<{ status: string }>(`/admin/price-records/${encodeURIComponent(id)}/approve`, { method: 'POST' })
}

export async function adminListStock(q = '', page = 1, pageSize = 20) {
  return adminRequest<{ items: StockRow[]; page: { total: number } }>(
    `/admin/stock?q=${encodeURIComponent(q)}&page=${page}&page_size=${pageSize}`,
  )
}

export async function adminRecordMovement(input: {
  warehouse_id: string
  variant_id: string
  movement_type: string
  quantity: number
  note?: string
}) {
  return adminRequest<{ id: string }>('/admin/stock/movements', { method: 'POST', body: JSON.stringify(input) })
}

export async function adminListAudit(action = '', page = 1, pageSize = 20) {
  return adminRequest<{ data: AuditRow[]; total: number }>(
    `/admin/audit-logs?action=${encodeURIComponent(action)}&page=${page}&page_size=${pageSize}`,
  )
}

export async function adminListRoles() {
  return adminRequest<{ data: RoleRow[] }>('/admin/roles')
}

export type WarehouseRow = {
  id: string
  name: string
  warehouse_code: string
  status: string
}

// No silent catch: swallowing the error made an empty dropdown look like "no warehouses".
export async function adminListWarehouses() {
  return adminRequest<{ items: WarehouseRow[] }>('/admin/warehouses')
}

// ── money (presentation only) ──
// Amounts travel as IRR integers; the UI shows toman (ADR-DATA-001).
export function formatToman(rial: number): string {
  const toman = Math.round(rial / 10)
  return toman.toLocaleString('fa-IR') + ' تومان'
}

// Return claims: the panel queue, then the staff decisions. Before the list existed staff could
// only act on an id they already knew.
export type ReturnRequest = {
  id: string
  order_id: string
  customer_id: string
  quantity: number
  reason: string
  status: 'REQUESTED' | 'APPROVED' | 'REJECTED' | 'RECEIVED' | 'REFUNDED'
  decision_note?: string
  created_at: string
}

export async function adminListReturns(status = '', page = 1, pageSize = 20) {
  const qs = new URLSearchParams({ page: String(page), page_size: String(pageSize) })
  if (status) qs.set('status', status)
  return adminRequest<{ items: ReturnRequest[]; page: { total: number } }>(`/admin/return-requests?${qs}`)
}

export async function adminDecideReturn(id: string, approve: boolean, note = '') {
  const action = approve ? 'approve' : 'reject'
  return adminRequest<ReturnRequest>(`/admin/return-requests/${encodeURIComponent(id)}/${action}`, {
    method: 'POST',
    body: JSON.stringify({ note }),
  })
}

export async function adminRefundReturn(id: string, amount: number, note = '') {
  return adminRequest<ReturnRequest>(`/admin/return-requests/${encodeURIComponent(id)}/refund`, {
    method: 'POST',
    body: JSON.stringify({ amount, note }),
  })
}

export async function adminReceiveReturn(id: string, note = '') {
  return adminRequest<ReturnRequest>(`/admin/return-requests/${encodeURIComponent(id)}/receive`, {
    method: 'POST',
    body: JSON.stringify({ note }),
  })
}

// ── reporting ──
export type DaySales = { date: string; orders: number; revenue: number }

export type Dashboard = {
  orders: {
    open: number
    by_status: Record<string, number>
    sales_today: number
    last_7_days: DaySales[]
  }
  inventory: { low_stock: number; out_of_stock: number; tracked: number }
  currency: string
  generated_at: string
}

export async function getDashboard() {
  return adminRequest<{ data: Dashboard }>('/admin/reports/dashboard')
}

// ── suppliers (C.2) ───────────────────────────────────────────────────────────
export type AdminSupplier = {
  id: string
  name: string
  supplier_type: string
  registration_number: string
  contact_name: string
  phone: string
  email: string
  address: string
  website: string
  status: string
  created_at: string
  updated_at: string
}

export async function adminListSuppliers(status = '', page = 1, pageSize = 20) {
  return adminRequest<{ data: AdminSupplier[]; total: number; page: number; page_size: number }>(
    `/admin/suppliers?status=${encodeURIComponent(status)}&page=${page}&page_size=${pageSize}`,
  )
}

export async function adminCreateSupplier(body: {
  name: string
  supplier_type?: string
  registration_number?: string
  contact_name?: string
  phone?: string
  email?: string
  address?: string
  website?: string
}) {
  return adminRequest<{ id: string }>('/admin/suppliers', {
    method: 'POST',
    body: JSON.stringify(body),
  })
}

export async function adminSetSupplierStatus(id: string, status: string) {
  return adminRequest<{ ok: boolean }>(`/admin/suppliers/${encodeURIComponent(id)}/status`, {
    method: 'PATCH',
    body: JSON.stringify({ status }),
  })
}

// ── fulfillment (C.2) ─────────────────────────────────────────────────────────
export type AdminFulfillmentOrder = {
  id: string
  order_id: string
  source_type: string
  warehouse_id: string
  supplier_id: string
  status: string
  estimated_ready_at?: string
  estimated_delivery_at?: string
  created_at: string
  updated_at: string
}

export type FulfillmentAction =
  | 'confirm'
  | 'processing'
  | 'ready'
  | 'shipped'
  | 'delivered'
  | 'cancel'
  | 'reject'

export async function adminListFulfillmentOrders(status = '', page = 1, pageSize = 20) {
  return adminRequest<{ data: AdminFulfillmentOrder[]; total: number; page: number; page_size: number }>(
    `/admin/fulfillment-orders?status=${encodeURIComponent(status)}&page=${page}&page_size=${pageSize}`,
  )
}

// One route per transition, because the API names the step rather than taking a target status:
// the server decides whether CONFIRMED → SHIPPED is legal, the panel only offers the step.
export async function adminFulfillmentAction(id: string, action: FulfillmentAction) {
  return adminRequest<{ ok: boolean }>(
    `/admin/fulfillment-orders/${encodeURIComponent(id)}/${action}`,
    { method: 'POST' },
  )
}

// ── pricing approval queue (C.2) ──────────────────────────────────────────────
export type PendingPriceRow = {
  id: string
  variant_id: string
  sku: string
  product_id: string
  product_title: string
  selling_price: number
  currency: string
  valid_from: string
  created_at: string
}

export async function adminListPendingPriceRecords(page = 1, pageSize = 20) {
  return adminRequest<{ data: PendingPriceRow[]; page: number; page_size: number; total: number }>(
    `/admin/price-records/pending?page=${page}&page_size=${pageSize}`,
  )
}

// ── categories (C.2) ──────────────────────────────────────────────────────────
export type AdminCategoryNode = {
  id: string
  parent_id?: string
  name: string
  slug: string
  description?: string
  sort_order: number
  status: string
  children?: AdminCategoryNode[]
}

export async function adminListCategories() {
  return adminRequest<{ data: AdminCategoryNode[] }>('/admin/categories')
}

export async function adminCreateCategory(body: {
  name: string
  slug: string
  parent_id?: string
  description?: string
  sort_order?: number
}) {
  return adminRequest<{ id: string }>('/admin/categories', {
    method: 'POST',
    body: JSON.stringify(body),
  })
}

// ── staff accounts (C.2) ──────────────────────────────────────────────────────
export type AdminUserRow = {
  id: string
  email: string
  full_name: string
  status: string
  roles: string[]
}

export async function adminListAdminUsers(page = 1, pageSize = 20) {
  return adminRequest<{ data: AdminUserRow[]; total: number; page: number; page_size: number }>(
    `/admin/users?page=${page}&page_size=${pageSize}`,
  )
}

export async function adminCreateAdminUser(body: {
  email: string
  full_name: string
  password: string
  roles?: string[]
}) {
  return adminRequest<{ id: string }>('/admin/users', {
    method: 'POST',
    body: JSON.stringify(body),
  })
}

// There is no DELETE: an operator who approved a refund has to stay in the audit trail, so a
// departing account is suspended, never removed.
export async function adminUpdateAdminUser(
  id: string,
  patch: { full_name?: string; status?: string; roles?: string[] },
) {
  return adminRequest<{ status: string }>(`/admin/users/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(patch),
  })
}

// ── media library (C.2) ───────────────────────────────────────────────────────
export type AdminMediaAsset = {
  id: string
  media_type: string
  storage_key: string
  alt_text: string
  created_at: string
}

export async function adminListMedia(mediaType = '', page = 1, pageSize = 20) {
  const q = new URLSearchParams({ page: String(page), page_size: String(pageSize) })
  if (mediaType) q.set('media_type', mediaType)
  return adminRequest<{ data: AdminMediaAsset[]; total: number; page: number; page_size: number }>(
    `/admin/media?${q.toString()}`,
  )
}

// Upload is multipart, so it cannot go through adminRequest: that helper sets a JSON
// Content-Type, and a FormData body needs the browser's own boundary.
export async function adminUploadMedia(file: File, mediaType: string, altText: string) {
  const token = adminToken()
  const fd = new FormData()
  fd.append('media_type', mediaType)
  fd.append('alt_text', altText)
  fd.append('file', file)
  const res = await fetch(`${BASE}/admin/media`, {
    method: 'POST',
    headers: {
      Accept: 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: fd,
  })
  if (!res.ok) {
    let message = `خطای ${res.status}`
    try {
      const body = (await res.json()) as { error?: string }
      if (body.error && res.status < 500) message = body.error
    } catch {
      /* non-JSON */
    }
    throw new ApiError(res.status, 'upload_failed', message)
  }
  return (await res.json()) as { data: AdminMediaAsset }
}

export async function adminDeleteMedia(id: string) {
  return adminRequest<{ ok: boolean }>(`/admin/media/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

// ── who am I (C.3) ────────────────────────────────────────────────────────────
// The panel decides no permissions itself: this route returns the codes the API's own checker
// would accept, so the menu and the guard cannot disagree. A screen the operator cannot use is
// hidden, not disabled — a disabled item still promises a capability that does not exist.
export async function adminMe() {
  return adminRequest<{ admin_user_id: string; permissions: string[] }>('/admin/me')
}

// ── product media (C.2b) ──────────────────────────────────────────────────────
// The product↔media relation lives in catalog (product_media), not in the media library: the
// library answers "which files do we have", this answers "which file is this product's".
export type AdminProductMedia = {
  id: string
  product_id: string
  variant_id?: string
  media_type: string
  storage_key: string
  alt_text?: string
  sort_order: number
  created_at: string
}

export async function adminListProductMedia(productId: string) {
  return adminRequest<{ data: AdminProductMedia[]; total: number }>(
    `/admin/products/${encodeURIComponent(productId)}/media`,
  )
}

export async function adminAttachProductMedia(
  productId: string,
  body: { storage_key: string; media_type?: string; alt_text?: string; sort_order?: number; variant_id?: string },
) {
  return adminRequest<{ id: string }>(`/admin/products/${encodeURIComponent(productId)}/media`, {
    method: 'POST',
    body: JSON.stringify(body),
  })
}

export async function adminDetachProductMedia(productId: string, mediaId: string) {
  return adminRequest<{ detached: string }>(
    `/admin/products/${encodeURIComponent(productId)}/media/${encodeURIComponent(mediaId)}`,
    { method: 'DELETE' },
  )
}
