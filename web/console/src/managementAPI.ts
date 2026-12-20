import { request } from '../../shared/src/api'
import type { paths } from '../../shared/src/managementAPI.generated'

type Path = keyof paths
type Method<P extends Path> = {
  [M in keyof paths[P]]-?: paths[P][M] extends { responses: object } ? M : never
}[keyof paths[P]]

type Parameter<O, K extends string> = O extends { parameters: infer Parameters }
  ? K extends keyof Parameters
    ? NonNullable<Parameters[K]>
    : never
  : never

type JSONContent<T> = T extends { content: { 'application/json': infer Value } } ? Value : never
type Body<O> = O extends { requestBody: infer Request } ? JSONContent<Request> : never

type Success<O> = O extends { responses: infer Responses }
  ? {
      [Code in keyof Responses]: Code extends number
        ? `${Code}` extends `2${number}`
          ? [JSONContent<Responses[Code]>] extends [never]
            ? undefined
            : JSONContent<Responses[Code]>
          : never
        : never
    }[keyof Responses]
  : never

type Options<O> = {
  query?: Parameter<O, 'query'>
} & ([Parameter<O, 'path'>] extends [never] ? { path?: never } : { path: Parameter<O, 'path'> }) &
  ([Body<O>] extends [never] ? { body?: never } : { body: Body<O> })

export type ManagementResponse<P extends Path, M extends Method<P>> = Success<paths[P][M]>
export type ManagementQuery<P extends Path, M extends Method<P>> = Parameter<paths[P][M], 'query'>

export function managementRequest<P extends Path, M extends Method<P> & string>(
  method: M,
  path: P,
  ...args: {} extends Options<paths[P][M]>
    ? [options?: NoInfer<Options<paths[P][M]>>]
    : [options: NoInfer<Options<paths[P][M]>>]
): Promise<ManagementResponse<P, M>> {
  const options = args[0]
  const fields = new Map(Object.entries(options?.path ?? {}))
  const expanded = path.replace(/\{([^}]+)\}/g, (_, name: string) => {
    const value = fields.get(name)
    if (value === undefined) throw new TypeError('Missing management path parameter: ' + name)
    return encodeURIComponent(String(value))
  })
  const query = new URLSearchParams()
  for (const [name, value] of Object.entries(options?.query ?? {})) {
    if (value !== undefined) query.set(name, Array.isArray(value) ? value.join(',') : String(value))
  }
  const search = query.toString()
  return request<ManagementResponse<P, M>>(
    '/manage/admin' + expanded + (search ? '?' + search : ''),
    method.toUpperCase(),
    options?.body,
  )
}
