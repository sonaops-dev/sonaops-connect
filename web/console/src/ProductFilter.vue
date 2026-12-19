<script setup lang="ts">
import { Select } from '@arco-design/web-vue'
import { computed } from 'vue'
import { t } from '../../shared/src/locale'
import { useProducts } from './products'

const { selectedProduct, productOptions, selectProduct } = useProducts()
const options = computed(() => [
  { value: '', label: t('products.all') },
  ...productOptions.value,
  ...(selectedProduct.value &&
  !productOptions.value.some(({ value }) => value === selectedProduct.value)
    ? [{ value: selectedProduct.value, label: t('products.scopeUnavailable') }]
    : []),
])
</script>

<template>
  <Select
    v-if="options.length > 1"
    class="product-filter"
    :model-value="selectedProduct"
    :aria-label="t('products.context')"
    :options="options"
    allow-search
    @change="selectProduct(String($event ?? ''))"
  />
</template>

<style scoped>
.product-filter {
  width: clamp(160px, 28vw, 240px);
  max-width: 100%;
}
</style>
