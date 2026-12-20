import { managementRequest } from './managementAPI'

export async function checkManagementOperationTypes() {
  const page = await managementRequest('get', '/apis', {
    query: { selected_ids: ['abc'] },
  })
  const id: string = page.items[0].id
  await managementRequest('post', '/services/{id}/test', { path: { id }, body: {} })
  await managementRequest('get', '/versions/{id}/performance', {
    path: { id: 7 },
    query: { minutes: 30 },
  })

  // @ts-expect-error The directory only supports GET in this client.
  await managementRequest('post', '/apis')
  // @ts-expect-error Path parameters must be supplied.
  await managementRequest('post', '/services/{id}/test', { body: {} })
  // @ts-expect-error The probe requires an empty JSON request body.
  await managementRequest('post', '/services/{id}/test', { path: { id } })
  // @ts-expect-error Page size is a number in the OpenAPI contract.
  await managementRequest('get', '/apis', { query: { limit: '25' } })
  // @ts-expect-error Release IDs are numeric, unlike service and API IDs.
  await managementRequest('get', '/versions/{id}/performance', { path: { id } })
  // @ts-expect-error Release confirmation requires a review revision.
  await managementRequest('post', '/change-sets/{id}/publish', { path: { id }, body: {} })
  // @ts-expect-error Pagination metadata is a cursor, not a count.
  const count: number = page.next_cursor
  return count
}
