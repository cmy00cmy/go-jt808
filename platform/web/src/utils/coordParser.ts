export interface SimWaypoint {
  lng: number
  lat: number
}

export const PRESET_ROUTES: Record<'beijing' | 'shenzhen' | 'shanghai', SimWaypoint[]> = {
  beijing: [
    { lng: 116.391275, lat: 39.906217 },
    { lng: 116.397451, lat: 39.908722 },
    { lng: 116.407396, lat: 39.9042 },
    { lng: 116.4162, lat: 39.9078 },
    { lng: 116.4184, lat: 39.9145 },
    { lng: 116.4088, lat: 39.9182 },
    { lng: 116.3979, lat: 39.9161 },
    { lng: 116.391275, lat: 39.906217 },
  ],
  shenzhen: [
    { lng: 114.057868, lat: 22.543099 },
    { lng: 114.0652, lat: 22.5448 },
    { lng: 114.0725, lat: 22.5419 },
    { lng: 114.0751, lat: 22.5356 },
    { lng: 114.0664, lat: 22.5318 },
    { lng: 114.0581, lat: 22.5352 },
    { lng: 114.057868, lat: 22.543099 },
  ],
  shanghai: [
    { lng: 121.473701, lat: 31.230416 },
    { lng: 121.4821, lat: 31.2335 },
    { lng: 121.4904, lat: 31.2368 },
    { lng: 121.4952, lat: 31.2298 },
    { lng: 121.4861, lat: 31.2249 },
    { lng: 121.4765, lat: 31.2261 },
    { lng: 121.473701, lat: 31.230416 },
  ],
}

function round6(n: number): number {
  return Math.round(n * 1e6) / 1e6
}

function pushValidatedPoint(
  lng: number,
  lat: number,
  swapLatLng: boolean,
  label: string,
  points: SimWaypoint[],
  errors: string[],
) {
  const realLng = swapLatLng ? lat : lng
  const realLat = swapLatLng ? lng : lat
  if (!Number.isFinite(realLng) || !Number.isFinite(realLat)) {
    errors.push(`${label}: 坐标包含非数字`)
    return
  }
  if (realLng < -180 || realLng > 180 || realLat < -90 || realLat > 90) {
    errors.push(`${label}: 超出范围 (${realLng}, ${realLat})`)
    return
  }
  points.push({ lng: round6(realLng), lat: round6(realLat) })
}

function extractFromJSON(data: any, swapLatLng: boolean, points: SimWaypoint[], errors: string[]) {
  if (!data) return
  if (Array.isArray(data)) {
    if (data.length >= 2 && typeof data[0] === 'number' && typeof data[1] === 'number') {
      pushValidatedPoint(Number(data[0]), Number(data[1]), swapLatLng, 'JSON 坐标对', points, errors)
      return
    }
    data.forEach((item, idx) => {
      if (Array.isArray(item) && item.length >= 2 && typeof item[0] === 'number' && typeof item[1] === 'number') {
        pushValidatedPoint(Number(item[0]), Number(item[1]), swapLatLng, `第 ${idx + 1} 项`, points, errors)
      } else if (item && typeof item === 'object') {
        const rawLng = item.lng ?? item.lon ?? item.longitude
        const rawLat = item.lat ?? item.latitude
        if (rawLng !== undefined && rawLat !== undefined) {
          pushValidatedPoint(Number(rawLng), Number(rawLat), swapLatLng, `第 ${idx + 1} 项`, points, errors)
        } else {
          extractFromJSON(item, swapLatLng, points, errors)
        }
      }
    })
    return
  }

  if (typeof data === 'object') {
    if (data.type === 'FeatureCollection' && Array.isArray(data.features)) {
      data.features.forEach((f: any) => extractFromJSON(f, swapLatLng, points, errors))
      return
    }
    if (data.type === 'Feature' && data.geometry) {
      extractFromJSON(data.geometry, swapLatLng, points, errors)
      return
    }
    if (data.type === 'Point' && Array.isArray(data.coordinates)) {
      extractFromJSON(data.coordinates, swapLatLng, points, errors)
      return
    }
    if (data.type === 'LineString' && Array.isArray(data.coordinates)) {
      extractFromJSON(data.coordinates, swapLatLng, points, errors)
      return
    }
    if (data.type === 'Polygon' && Array.isArray(data.coordinates?.[0])) {
      extractFromJSON(data.coordinates[0], swapLatLng, points, errors)
      return
    }
    const rawLng = data.lng ?? data.lon ?? data.longitude
    const rawLat = data.lat ?? data.latitude
    if (rawLng !== undefined && rawLat !== undefined) {
      pushValidatedPoint(Number(rawLng), Number(rawLat), swapLatLng, 'JSON 对象', points, errors)
    }
  }
}

export function parseWaypointsText(
  raw: string,
  swapLatLng = false,
): { points: SimWaypoint[]; errors: string[] } {
  const points: SimWaypoint[] = []
  const errors: string[] = []
  const trimmed = (raw || '').trim()
  if (!trimmed) {
    return { points, errors }
  }

  if (trimmed.startsWith('{') || trimmed.startsWith('[')) {
    try {
      const parsed = JSON.parse(trimmed)
      extractFromJSON(parsed, swapLatLng, points, errors)
      if (points.length > 0 || errors.length > 0) {
        return { points, errors }
      }
    } catch {
      // fall through to line-by-line parser
    }
  }

  const lines = trimmed.split(/\r?\n|;|\|/)
  lines.forEach((line, idx) => {
    const cleaned = line
      .replace(/#.*$/, '')
      .replace(/\/\/.*$/, '')
      .trim()
      .replace(/^\d+[.)、:\s]+(?=-?\d)/, '')
      .trim()
    if (!cleaned) return

    const parts = cleaned.split(/[,\uFF0C\s]+/).filter(Boolean)
    if (parts.length < 2) {
      errors.push(`第 ${idx + 1} 行格式无效: "${cleaned}"`)
      return
    }
    const a = Number(parts[0])
    const b = Number(parts[1])
    pushValidatedPoint(a, b, swapLatLng, `第 ${idx + 1} 行`, points, errors)
  })

  return { points, errors }
}

export function formatWaypointsText(points: SimWaypoint[]): string {
  return points.map((p) => `${p.lng.toFixed(6)},${p.lat.toFixed(6)}`).join('\n')
}
