import type {
  EcosystemItem,
  ImportFacet,
  ProviderConfig,
  ProviderImports,
} from './types'

export type ProvidersMap = Record<string, ProviderConfig> | undefined

export function isImportChecked(
  providers: ProvidersMap,
  providerId: string,
  facet: ImportFacet,
  itemId: string,
): boolean {
  const list = providers?.[providerId]?.imports?.[facet]
  if (!Array.isArray(list)) return false
  return list.includes(itemId)
}

export function toggleProviderImport(
  providers: ProvidersMap,
  providerId: string,
  facet: ImportFacet,
  itemId: string,
): Record<string, ProviderConfig> {
  const currentMap = providers ?? {}
  const currentCfg = currentMap[providerId] ?? {}
  const currentImports: ProviderImports = currentCfg.imports ?? {}
  const currentList = currentImports[facet] ?? []

  const exists = currentList.includes(itemId)
  const nextList = exists
    ? currentList.filter((id) => id !== itemId)
    : [...currentList, itemId]

  return {
    ...currentMap,
    [providerId]: {
      ...currentCfg,
      imports: {
        ...currentImports,
        [facet]: nextList,
      },
    },
  }
}

export function selectAllProviderImports(
  providers: ProvidersMap,
  providerId: string,
  facet: ImportFacet,
  items: EcosystemItem[],
): Record<string, ProviderConfig> {
  const currentMap = providers ?? {}
  const currentCfg = currentMap[providerId] ?? {}
  const currentImports: ProviderImports = currentCfg.imports ?? {}

  const seen = new Set<string>()
  const nextList: string[] = []
  for (const item of items) {
    if (item.id && !seen.has(item.id)) {
      seen.add(item.id)
      nextList.push(item.id)
    }
  }

  return {
    ...currentMap,
    [providerId]: {
      ...currentCfg,
      imports: {
        ...currentImports,
        [facet]: nextList,
      },
    },
  }
}

export function clearProviderImports(
  providers: ProvidersMap,
  providerId: string,
  facet: ImportFacet,
): Record<string, ProviderConfig> {
  const currentMap = providers ?? {}
  const currentCfg = currentMap[providerId] ?? {}
  const currentImports: ProviderImports = currentCfg.imports ?? {}

  return {
    ...currentMap,
    [providerId]: {
      ...currentCfg,
      imports: {
        ...currentImports,
        [facet]: [],
      },
    },
  }
}

export function isProviderEnabled(
  providers: ProvidersMap,
  providerId: string,
): boolean {
  const enabled = providers?.[providerId]?.enabled
  return enabled === undefined ? true : enabled
}

export function setProviderEnabled(
  providers: ProvidersMap,
  providerId: string,
  enabled: boolean,
): Record<string, ProviderConfig> {
  const currentMap = providers ?? {}
  const currentCfg = currentMap[providerId] ?? {}
  return {
    ...currentMap,
    [providerId]: {
      ...currentCfg,
      enabled,
    },
  }
}
