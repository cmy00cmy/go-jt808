import type L from 'leaflet'

/**
 * Extracts Leaflet [lat, lng][][] polygon rings from a GeoJSON Feature or Geometry,
 * stripping the closing duplicate vertex so Leaflet-Geoman renders clean edit handles.
 */
export function geoJsonToPolygonLatLngs(geojson: any): [number, number][][] | null {
  if (!geojson || typeof geojson !== 'object') return null
  const geom = geojson.type === 'Feature' ? geojson.geometry : geojson
  if (!geom || geom.type !== 'Polygon' || !Array.isArray(geom.coordinates)) {
    return null
  }
  const rings: [number, number][][] = []
  for (const ring of geom.coordinates) {
    if (!Array.isArray(ring) || ring.length < 3) continue
    const latlngs: [number, number][] = ring.map((pt: number[]) => [Number(pt[1]), Number(pt[0])])
    if (latlngs.length > 3) {
      const first = latlngs[0]
      const last = latlngs[latlngs.length - 1]
      if (Math.abs(first[0] - last[0]) < 1e-9 && Math.abs(first[1] - last[1]) < 1e-9) {
        latlngs.pop()
      }
    }
    if (latlngs.length >= 3) {
      rings.push(latlngs)
    }
  }
  return rings.length > 0 ? rings : null
}

export interface ExtractedFenceGeometry {
  fence_type: 'circle' | 'polygon'
  center_lng: number
  center_lat: number
  radius_m: number
  geojson: any
}

export function extractFencePayloadFromLayer(
  layer: L.Layer,
  fenceType: 'circle' | 'polygon',
): ExtractedFenceGeometry {
  if (fenceType === 'circle') {
    const circle = layer as L.Circle
    const ll = circle.getLatLng()
    return {
      fence_type: 'circle',
      center_lng: ll.lng,
      center_lat: ll.lat,
      radius_m: Math.max(1, Math.round(circle.getRadius())),
      geojson: { type: 'Point', coordinates: [ll.lng, ll.lat] },
    }
  }
  const poly = layer as L.Polygon
  return {
    fence_type: 'polygon',
    center_lng: 0,
    center_lat: 0,
    radius_m: 0,
    geojson: poly.toGeoJSON(),
  }
}
