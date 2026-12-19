import { computed, inject, provide, type ComputedRef, type InjectionKey } from 'vue'
import { usePageData } from '../../shared/src/pageData'
import { admin, type GroupChoice, type Product, type ServiceChoice } from './consoleAPI'

function createProductContext(
  selectedProduct: ComputedRef<string>,
  selectProduct: (id: string) => void,
) {
  const catalog = usePageData(() => admin.list<Product>('products'), [], { immediate: false })
  const productOptions = computed(() =>
    catalog.data.value.map((product) => ({ value: product.id, label: product.name })),
  )
  return { ...catalog, selectedProduct, productOptions, selectProduct }
}

const productContextKey: InjectionKey<ReturnType<typeof createProductContext>> = Symbol('products')

export function provideProducts(
  selectedProduct: ComputedRef<string>,
  selectProduct: (id: string) => void,
) {
  const context = createProductContext(selectedProduct, selectProduct)
  provide(productContextKey, context)
  return context
}

export function useProducts() {
  const context = inject(productContextKey)
  if (!context) throw new Error('Product context is unavailable')
  return context
}

export function productHref(page: 'apis' | 'api-groups' | 'services', id: string) {
  return '#' + page + (id ? '?' + new URLSearchParams({ product_id: id }) : '')
}

export function productLabel(group: Pick<GroupChoice, 'name' | 'product'>) {
  return group.product ? `${group.product} · ${group.name}` : group.name
}

export function acceptsService(productID: string, service: ServiceChoice) {
  return (
    service.owner_product_id === productID ||
    (service.shared_product_ids?.includes(productID) ?? false)
  )
}

export function servicesForGroup<T extends ServiceChoice>(
  groups: GroupChoice[],
  groupID: string,
  services: T[],
) {
  const group = groups.find((item) => item.id === groupID)
  return group ? services.filter((service) => acceptsService(group.product_id, service)) : []
}
