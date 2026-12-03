import L from 'leaflet'
import 'leaflet/dist/leaflet.css'

export interface TiandituMapController {
  map: L.Map
  hasTiandituToken: boolean
  setBaseLayer: (mode: 'vec' | 'img') => void
  destroy: () => void
}

/**
 * Initializes a WGS-84 (EPSG:4326 / WebMercator _w tiles) Leaflet map backed by Tianditu official tiles.
 * Falls back cleanly to OpenStreetMap when tianditu_token is not yet configured.
 */
export function createTiandituMap(
  el: HTMLElement,
  tiandituToken: string,
  options?: { center?: [number, number]; zoom?: number },
): TiandituMapController {
  const map = L.map(el, {
    center: options?.center || [39.9087, 116.3975],
    zoom: options?.zoom || 12,
    zoomControl: true,
    attributionControl: true,
  })

  const token = (tiandituToken || '').trim()
  const subdomains = ['0', '1', '2', '3', '4', '5', '6', '7']

  let vecGroup: L.LayerGroup
  let imgGroup: L.LayerGroup

  if (token) {
    const vecBase = L.tileLayer(
      `https://t{s}.tianditu.gov.cn/vec_w/wmts?SERVICE=WMTS&REQUEST=GetTile&VERSION=1.0.0&LAYER=vec&STYLE=default&TILEMATRIXSET=w&FORMAT=tiles&TILEMATRIX={z}&TILEROW={y}&TILECOL={x}&tk=${encodeURIComponent(token)}`,
      { subdomains, maxZoom: 18, attribution: '© 天地图 (WGS-84)' },
    )
    const vecLabel = L.tileLayer(
      `https://t{s}.tianditu.gov.cn/cva_w/wmts?SERVICE=WMTS&REQUEST=GetTile&VERSION=1.0.0&LAYER=cva&STYLE=default&TILEMATRIXSET=w&FORMAT=tiles&TILEMATRIX={z}&TILEROW={y}&TILECOL={x}&tk=${encodeURIComponent(token)}`,
      { subdomains, maxZoom: 18 },
    )
    const imgBase = L.tileLayer(
      `https://t{s}.tianditu.gov.cn/img_w/wmts?SERVICE=WMTS&REQUEST=GetTile&VERSION=1.0.0&LAYER=img&STYLE=default&TILEMATRIXSET=w&FORMAT=tiles&TILEMATRIX={z}&TILEROW={y}&TILECOL={x}&tk=${encodeURIComponent(token)}`,
      { subdomains, maxZoom: 18, attribution: '© 天地图影像 (WGS-84)' },
    )
    const imgLabel = L.tileLayer(
      `https://t{s}.tianditu.gov.cn/cia_w/wmts?SERVICE=WMTS&REQUEST=GetTile&VERSION=1.0.0&LAYER=cia&STYLE=default&TILEMATRIXSET=w&FORMAT=tiles&TILEMATRIX={z}&TILEROW={y}&TILECOL={x}&tk=${encodeURIComponent(token)}`,
      { subdomains, maxZoom: 18 },
    )
    vecGroup = L.layerGroup([vecBase, vecLabel])
    imgGroup = L.layerGroup([imgBase, imgLabel])
  } else {
    const osm = L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
      maxZoom: 19,
      attribution: '© OpenStreetMap (WGS-84) · 请在系统设置配置天地图 Token',
    })
    const esriSat = L.tileLayer(
      'https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}',
      { maxZoom: 18, attribution: '© Esri World Imagery (WGS-84)' },
    )
    vecGroup = L.layerGroup([osm])
    imgGroup = L.layerGroup([esriSat])
  }

  vecGroup.addTo(map)
  let currentMode: 'vec' | 'img' = 'vec'

  const setBaseLayer = (mode: 'vec' | 'img') => {
    if (mode === currentMode) return
    if (mode === 'img') {
      map.removeLayer(vecGroup)
      imgGroup.addTo(map)
    } else {
      map.removeLayer(imgGroup)
      vecGroup.addTo(map)
    }
    currentMode = mode
  }

  return {
    map,
    hasTiandituToken: Boolean(token),
    setBaseLayer,
    destroy: () => map.remove(),
  }
}

export function createVehicleDivIcon(label: string, online: boolean, alarm: boolean, direction: number): L.DivIcon {
  const color = alarm ? '#ef4444' : online ? '#10b981' : '#94a3b8'
  const ring = alarm ? 'box-shadow: 0 0 0 6px rgba(239,68,68,0.28);' : online ? 'box-shadow: 0 2px 8px rgba(16,185,129,0.45);' : ''
  return L.divIcon({
    className: 'vehicle-marker-wrap',
    iconSize: [36, 36],
    iconAnchor: [18, 18],
    html: `
      <div style="display:flex;flex-direction:column;align-items:center;pointer-events:auto;">
        <div style="width:28px;height:28px;border-radius:50%;background:${color};border:2px solid #fff;display:flex;align-items:center;justify-content:center;${ring}transform:rotate(${direction || 0}deg);">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="#fff">
            <path d="M12 2L19 20L12 16L5 20L12 2Z"/>
          </svg>
        </div>
        <span style="margin-top:2px;padding:1px 6px;border-radius:4px;background:rgba(15,23,42,0.85);color:#fff;font-size:11px;white-space:nowrap;line-height:14px;">${label}</span>
      </div>
    `,
  })
}
