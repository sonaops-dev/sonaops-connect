import { computed, inject, provide, ref, type InjectionKey } from 'vue'
import { usePageData } from '../../shared/src/pageData'
import { admin, type Group, type Product, type ServiceChoice } from './consoleAPI'

function createProductContext() {
  const catalog = usePageData(() => admin.list<Product>('products'), [], { immediate: false })
  const selectedProduct = ref('')
  const productOptions = computed(() =>
    catalog.data.value.map((product) => ({ value: product.id, label: product.name })),
  )
  function selectProduct(id: string) {
    selectedProduct.value = catalog.data.value.some((product) => product.id === id) ? id : ''
  }
  async function refresh() {
    await catalog.refresh()
    if (catalog.status.value === 'ready') selectProduct(selectedProduct.value)
  }
  return { ...catalog, refresh, selectedProduct, productOptions, selectProduct }
}

const productContextKey: InjectionKey<ReturnType<typeof createProductContext>> = Symbol('products')

export function provideProducts() {
  const context = createProductContext()
  provide(productContextKey, context)
  return context
}

export function useProducts() {
  const context = inject(productContextKey)
  if (!context) throw new Error('Product context is unavailable')
  return context
}

export function productLabel(group: Pick<Group, 'name' | 'product'>) {
  return group.product ? `${group.product} · ${group.name}` : group.name
}

export function acceptsService(productID: string, service: ServiceChoice) {
  return (
    service.owner_product_id === productID ||
    (service.shared_product_ids?.includes(productID) ?? false)
  )
}

export function servicesForGroup<T extends ServiceChoice>(
  groups: Group[],
  groupID: string,
  services: T[],
) {
  const group = groups.find((item) => item.id === groupID)
  return group ? services.filter((service) => acceptsService(group.product_id, service)) : []
}
