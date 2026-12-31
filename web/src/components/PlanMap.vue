<script setup lang="ts">
import L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { detailAt, escapeHTML, group, groupHTML, groupTitle, markerHTML, type Detail, type Group, type Marker } from '../markers'
import type { Line, Reference } from '../links'
import type { Crop, PlanVersion } from '../state'
import { levelOf, percent, widthOf } from '../traffic'

const props = defineProps<{
  planId: number
  version: PlanVersion
  render: 'light' | 'dark' | 'original'
  crop: Crop | null
  markers: Marker[]
  selected: number | null
  /** A click gives a position instead of being ignored. */
  picking: boolean
  /** Starts with the whole plan instead of the last view. */
  fitted: boolean
  /** Device that can be dragged. */
  moving: number | null
  /** Any device can be dragged with Ctrl held. */
  shortcut: boolean
  /** Useful area being chosen. The whole plan is then visible. */
  frame: Crop | null
  lines: Line[]
  references: Reference[]
  /** On a screen: the whole plan, that nobody touches, with larger markers. */
  still?: { magnify: number; separate: boolean }
}>()
const emit = defineEmits<{
  /** link: with Shift, to link it to the selected one. */
  select: [ids: number[], link: boolean]
  pick: [x: number, y: number]
  move: [id: number, x: number, y: number]
  /** Ctrl+click on a device. */
  grab: [id: number]
  frame: [frame: Crop]
  /** Devices of another plan. */
  follow: [ids: number[]]
}>()

// At zoom level `native`, one pixel of a plan converted at the usual resolution
// is one pixel of the screen. Positions do not depend on it.
const native = 5
const reference = () => (props.version.kind === 'pdf' ? 400 / 72 : 1)

const box = ref<HTMLElement>()
let map: L.Map | undefined
let tiles: L.TileLayer | undefined
let mask: L.Polygon | undefined
const layer = L.layerGroup()
const drawn = new Map<string, L.Marker>()
const wires = L.layerGroup()
const tags = L.layerGroup()

const pixels = () => (map ? reference() * 2 ** (map.getZoom() - native) : 1)
const area = (): L.LatLngBounds => L.latLngBounds([0, 0], [props.version.height, props.version.width])
const useful = (): L.LatLngBounds => (props.crop && !props.frame ? L.latLngBounds([props.crop.y0, props.crop.x0], [props.crop.y1, props.crop.x1]) : area())

function drawTiles(): void {
  if (!map) return
  const v = props.version
  // Tiles made at half the resolution are simply used one level earlier.
  const halvings = Math.round(Math.log2(reference() / v.scale))
  const sharp = window.devicePixelRatio >= 1.5 ? 1 : 0
  const old = tiles
  tiles = L.tileLayer(`/api${props.still ? '/tv' : ''}/tiles/${v.files}/${props.render}/{z}/{y}/{x}`, {
    tileSize: 256 / 2 ** sharp,
    zoomOffset: v.maxZoom - native + halvings + sharp,
    minNativeZoom: native - halvings - v.maxZoom - sharp,
    maxNativeZoom: native - halvings - sharp,
    minZoom: -10,
    maxZoom: 10,
    bounds: area(),
    noWrap: true,
    keepBuffer: 1,
  }).addTo(map)
  if (old) {
    // The previous render stays under the new one until it is drawn.
    const remove = () => old.remove()
    tiles.once('load', remove)
    setTimeout(remove, 3000)
  }
}

/**
 * The dark tiles are made once, in grey. This gives them the colour of the
 * theme: a filter on the whole map would slow the zoom down on a phone.
 */
let shade: L.LayerGroup | undefined
const clear = 'data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw=='
function drawShade(): void {
  shade?.remove()
  shade = undefined
  if (!map || props.render !== 'dark') return
  const { width, height } = props.version
  const far = 10 * Math.max(width, height)
  shade = L.layerGroup([
    L.imageOverlay(clear, area(), { pane: 'shade', className: 'plan-shade' }),
    // What the last tiles draw beyond the edge of the plan.
    L.polygon(
      [
        [[-far, -far], [-far, far], [far, far], [far, -far]],
        [[0, 0], [0, width], [height, width], [height, 0]],
      ],
      { pane: 'shade', className: 'plan-edge', interactive: false, stroke: false, fillOpacity: 1 },
    ),
  ]).addTo(map)
}

function drawMask(): void {
  mask?.remove()
  mask = undefined
  const c = props.frame ?? props.crop
  if (!map || !c) return
  const far = 10 * Math.max(props.version.width, props.version.height)
  mask = L.polygon(
    [
      [[-far, -far], [-far, far], [far, far], [far, -far]],
      [[c.y0, c.x0], [c.y0, c.x1], [c.y1, c.x1], [c.y1, c.x0]],
    ],
    { className: props.frame ? 'plan-mask choosing' : 'plan-mask', interactive: false, stroke: props.frame !== null, weight: 3, fillOpacity: props.frame ? 0.7 : 1 },
  ).addTo(map)
}

function fit(): void {
  // The bar under the plan must not hide the corners to drag.
  map?.fitBounds(useful(), props.frame ? { animate: false, paddingTopLeft: [24, 24], paddingBottomRight: [24, 210] } : { animate: false })
}

/** The whole useful area is on the screen. */
const whole = ref(true)
function checkWhole(): void {
  if (!map) return
  const b = useful()
  const slack = 2 / pixels() // rounding, not a move
  const v = map.getBounds()
  whole.value = v.getWest() <= b.getWest() + slack && v.getEast() >= b.getEast() - slack && v.getSouth() <= b.getSouth() + slack && v.getNorth() >= b.getNorth() - slack
}

// Choice of the useful area: one handle per corner.

const corners = [
  ['x0', 'y0', 'Coin en haut à gauche'],
  ['x1', 'y0', 'Coin en haut à droite'],
  ['x1', 'y1', 'Coin en bas à droite'],
  ['x0', 'y1', 'Coin en bas à gauche'],
] as const
let handles: L.Marker[] = []

function drawHandles(): void {
  for (const h of handles) h.remove()
  handles = []
  if (!map || !props.frame) return
  const frame = props.frame
  for (const [x, y, title] of corners) {
    const handle = L.marker([frame[y], frame[x]], {
      icon: L.divIcon({ className: 'handle', iconSize: [44, 44], html: '<span></span>' }),
      draggable: true,
      title,
      alt: title,
      zIndexOffset: 20_000,
    })
    handle.on('drag', () => {
      if (!props.frame) return
      const at = handle.getLatLng()
      const { width, height } = props.version
      const least = Math.min(width, height) / 20
      const f = { ...props.frame }
      f[x] = x === 'x0' ? Math.max(0, Math.min(at.lng, f.x1 - least)) : Math.min(width, Math.max(at.lng, f.x0 + least))
      f[y] = y === 'y0' ? Math.max(0, Math.min(at.lat, f.y1 - least)) : Math.min(height, Math.max(at.lat, f.y0 + least))
      emit('frame', f)
    })
    handle.on('dragend', placeHandles)
    handles.push(handle.addTo(map))
  }
}

function placeHandles(): void {
  const f = props.frame
  if (!f) return
  corners.forEach(([x, y], i) => {
    handles[i]?.setLatLng([f[y], f[x]])
  })
}

function limit(): void {
  if (!map) return
  map.setMinZoom(-10)
  map.setMinZoom(Math.min(map.getBoundsZoom(useful()) - (props.frame ? 2 : 0.5), native))
  hold()
}

/**
 * Keeps the centre of the screen on the plan. Every point can thus be brought
 * under the crosshair, and the plan never moves back by itself while aiming.
 */
function hold(): void {
  if (!map) return
  const b = useful()
  const half = map.getSize().divideBy(2 * pixels())
  map.setMaxBounds([
    [b.getSouth() - half.y - 1, b.getWest() - half.x - 1],
    [b.getNorth() + half.y + 1, b.getEast() + half.x + 1],
  ])
}

/** What the markers show at this zoom. A screen shows all it can at once. */
function detail(): Detail {
  if (!map) return 'labels'
  if (!props.still) return detailAt(map.getZoom())
  const all = props.markers.length
  return group(props.markers, scale(), 'labels', () => false).length > all * 0.85 ? 'labels' : 'icons'
}
/** Pixels per unit, for markers of the usual size. */
const scale = () => pixels() / (props.still?.magnify ?? 1)

/** From this zoom level, the load of a busy link is written on it. */
const loadZoom = 3
let drawnLines = ''
function drawLines(): void {
  // Read again every few seconds: most of the time, nothing to draw differs.
  const drawing = JSON.stringify([props.lines, props.still?.magnify, map && map.getZoom() >= loadZoom])
  if (!map || drawing === drawnLines) return
  drawnLines = drawing
  wires.clearLayers()
  // The highlighted ones above the others.
  for (const l of [...props.lines].sort((a, b) => Number(a.picked) - Number(b.picked))) {
    const level = l.cut ? null : levelOf(l.load)
    L.polyline([[l.from.y, l.from.x], [l.to.y, l.to.x]], {
      pane: 'wires',
      interactive: false,
      className: ['wire', l.cut && 'cut', level, l.picked && 'picked'].filter(Boolean).join(' '),
      weight: Math.max(l.picked ? 4 : 2, l.cut ? 0 : widthOf(l.load)) * (props.still?.magnify ?? 1),
      ...(l.cut ? { dashArray: '7 6' } : {}),
    }).addTo(wires)
    // Not told by the colour alone.
    if (level && level !== 'low' && (props.still || l.picked || map.getZoom() >= loadZoom)) {
      L.marker([(l.from.y + l.to.y) / 2, (l.from.x + l.to.x) / 2], {
        interactive: false,
        keyboard: false,
        icon: L.divIcon({ className: 'marker-point', iconSize: [0, 0], html: `<span class="load ${level}">${percent(l.load ?? 0)}</span>` }),
      }).addTo(wires)
    }
  }
}

/** The devices linked on another plan, under the marker. */
function drawReferences(): void {
  tags.clearLayers()
  if (!map || props.still) return
  const close = detailAt(map.getZoom()) === 'labels'
  const seen = map.getBounds().pad(0.3)
  for (const r of props.references) {
    if (!seen.contains([r.y, r.x]) || !(close || props.markers.some((m) => m.id === props.selected && m.x === r.x && m.y === r.y))) continue
    const title = `Lien vers ${r.text}`
    const tag = L.marker([r.y, r.x], {
      icon: L.divIcon({ className: 'marker-point', iconSize: [0, 0], html: `<span class="reference">↗ ${escapeHTML(r.text)}</span>` }),
      title,
      alt: title,
      zIndexOffset: 8_000,
    })
    tag.on('click', () => emit('follow', r.ids))
    tag.addTo(tags)
    // The security policy of the pages refuses a style written in the HTML.
    tag.getElement()?.style.setProperty('--rank', String(r.rank))
  }
}

function icon(g: Group): { html: string; title: string } {
  const [m] = g.markers
  const title = groupTitle(g)
  if (g.markers.length > 1 || !m) return { html: groupHTML(g), title }
  const selected = m.id === props.selected
  // An outage always keeps its number.
  const small = map && detail() !== 'labels' && !selected && m.state !== 'down'
  const moving = m.id === props.moving
  return { html: markerHTML(m, { icon: small === true && !moving, selected, moving }), title }
}

// Dragging a device. Leaflet's own dragging has no Ctrl key, and would draw the
// marker under the finger instead of keeping the distance.
let carrying = false
/** Until when a click is only the end of a drag. */
let quiet = 0

function carry(e: PointerEvent, m: Marker, marker: L.Marker): void {
  const moving = m.id === props.moving
  if (!map || carrying || e.button !== 0 || !(moving || (props.shortcut && (e.ctrlKey || e.metaKey)))) return
  const el = e.currentTarget as HTMLElement
  const origin = marker.getLatLng()
  const start = L.point(e.clientX, e.clientY)
  const offset = map.latLngToContainerPoint(origin).subtract(start)
  let pointer = start
  let moved = false
  let frame = 0
  carrying = true
  el.setPointerCapture(e.pointerId)

  const follow = () => map && marker.setLatLng(map.containerPointToLatLng(pointer.add(offset)))
  // Near an edge, the plan moves so that the device can go further.
  const scroll = () => {
    if (!map || !carrying) return
    const r = map.getContainer().getBoundingClientRect()
    const push = (at: number, from: number, to: number) => (at < from + 32 ? -7 : at > to - 32 ? 7 : 0)
    const by = L.point(push(pointer.x, r.left, r.right), push(pointer.y, r.top, r.bottom))
    if (moved && (by.x || by.y)) {
      map.panBy(by, { animate: false })
      follow()
    }
    frame = requestAnimationFrame(scroll)
  }
  frame = requestAnimationFrame(scroll)

  const onMove = (p: PointerEvent) => {
    pointer = L.point(p.clientX, p.clientY)
    moved ||= pointer.distanceTo(start) > 4
    if (moved) follow()
  }
  const end = (p: PointerEvent) => {
    cancelAnimationFrame(frame)
    el.removeEventListener('pointermove', onMove)
    el.removeEventListener('pointerup', end)
    el.removeEventListener('pointercancel', end)
    carrying = false
    quiet = performance.now() + 150
    const at = marker.getLatLng()
    if (p.type === 'pointerup') {
      if (moved) emit('move', m.id, at.lng, at.lat)
      else if (!moving) emit('grab', m.id)
    }
    // Back to its place, unless the new one was accepted.
    void nextTick(() => {
      marker.setLatLng(origin)
      drawMarkers()
    })
  }
  el.addEventListener('pointermove', onMove)
  el.addEventListener('pointerup', end)
  el.addEventListener('pointercancel', end)
}

/** Lets a device be dragged instead of the plan under it. */
function listen(m: Marker, marker: L.Marker): void {
  const el = marker.getElement()
  if (!el) return
  el.addEventListener('pointerdown', (e) => carry(e, m, marker))
  for (const type of ['pointerdown', 'mousedown', 'touchstart'] as const) {
    el.addEventListener(type, (e) => {
      // Shift would start a zoom on an area, or select some text.
      const linking = props.shortcut && (e as MouseEvent).shiftKey
      if (carrying || linking) e.stopPropagation()
      if (linking) e.preventDefault()
    })
  }
}

const onTop = (m: Marker) => m.id === props.selected || m.id === props.moving || m.unsaved
/** On a screen, nobody can open a group to find the outages. */
const apart = () => props.still !== undefined && props.markers.filter((m) => m.state === 'down').length <= 12

/** Draws only what is near the screen, and changes only what differs. */
function drawMarkers(): void {
  if (!map || carrying) return
  const seen = map.getBounds().pad(0.3)
  const outages = apart()
  const groups = group(props.markers, scale(), detail(), (m) => props.still?.separate || onTop(m) || (outages && m.state === 'down'))
  const wanted = new Set<string>()
  for (const g of groups) {
    if (!seen.contains([g.y, g.x])) continue
    const { html, title } = icon(g)
    const key = `${g.x},${g.y},${g.markers.map((m) => m.id).join('-')},${html}`
    wanted.add(key)
    if (drawn.has(key)) continue
    const marker = L.marker([g.y, g.x], {
      icon: L.divIcon({ className: 'marker-point', iconSize: [0, 0], html }),
      title,
      alt: title,
      // Selected and unsaved markers above the others, then the outages and what they cut.
      zIndexOffset: g.markers.some(onTop) ? 10_000 : g.markers.some((m) => m.state === 'down') ? 5_000 : g.markers.some((m) => m.state === 'unreachable') ? 2_500 : 0,
    })
    marker.on('click', (e) => open(g, withShift(e)))
    marker.addTo(layer)
    marker.getElement()?.setAttribute('aria-label', title)
    const [only] = g.markers
    if (g.markers.length === 1 && only) listen(only, marker)
    drawn.set(key, marker)
  }
  for (const [key, marker] of drawn) {
    if (wanted.has(key)) continue
    marker.remove()
    drawn.delete(key)
  }
}

const withShift = (e: L.LeafletMouseEvent) => props.shortcut && e.originalEvent.shiftKey

function open(g: Group, link: boolean): void {
  if (!map || performance.now() < quiet) return
  const ids = g.markers.map((m) => m.id)
  if (ids.length > 1) {
    const b = L.latLngBounds(g.markers.map((m) => L.latLng(m.y, m.x)))
    const zoom = Math.min(map.getBoundsZoom(b.pad(0.2)), map.getMaxZoom())
    const before = map.getZoom()
    // Zooming in is useless when they are at the same place.
    if (before < map.getMaxZoom() - 0.1 && b.getSouthWest().distanceTo(b.getNorthEast()) > 0) {
      map.setView(b.getCenter(), Math.max(zoom, before + 1))
      return
    }
  }
  emit('select', ids, link)
}

onMounted(() => {
  if (!box.value) return
  const f = reference() / 2 ** native
  map = L.map(box.value, {
    crs: L.Util.extend({}, L.CRS.Simple, { transformation: L.transformation(f, 0, f, 0) }),
    zoomControl: false,
    attributionControl: false,
    zoomSnap: 0.25,
    wheelPxPerZoomLevel: 100,
    maxZoom: native + 1,
    maxBoundsViscosity: 0.8,
    ...(props.still ? { dragging: false, touchZoom: false, scrollWheelZoom: false, doubleClickZoom: false, boxZoom: false, keyboard: false, zoomSnap: 0 } : {}),
  })
  map.createPane('shade').style.zIndex = '300' // above the tiles, under the links
  map.createPane('wires').style.zIndex = '350' // above the tiles, under the mask and the markers
  // A mouse has no pinch gesture.
  if (!props.still && matchMedia('(pointer: fine)').matches) L.control.zoom({ position: 'topright', zoomInTitle: 'Zoomer', zoomOutTitle: 'Dézoomer' }).addTo(map)
  const view = props.fitted || props.frame ? undefined : views.get(props.planId)
  if (view) map.setView(view.center, view.zoom, { animate: false })
  else fit()
  limit()
  wires.addTo(map)
  layer.addTo(map)
  tags.addTo(map)
  drawTiles()
  drawShade()
  drawMask()
  drawHandles()
  drawLines()
  drawMarkers()
  drawReferences()
  checkWhole()
  map.on('zoomend', hold)
  map.on('moveend zoomend', () => {
    if (!map) return
    if (!props.still) views.set(props.planId, { center: map.getCenter(), zoom: map.getZoom() })
    checkWhole()
    drawMarkers()
    drawReferences()
    drawLines()
  })
  // A new press is a real click, however fast it comes after a drag.
  box.value.addEventListener('pointerdown', () => (quiet = 0), true)
  map.on('click', (e: L.LeafletMouseEvent) => {
    if (performance.now() < quiet) return
    if (props.picking) {
      // With Ctrl or Shift, the aim was a device to move or to link, just missed.
      if (!e.originalEvent.ctrlKey && !e.originalEvent.metaKey && !withShift(e)) emit('pick', e.latlng.lng, e.latlng.lat)
    }
    else emit('select', [], withShift(e))
  })
  resize.observe(box.value)
})
const resize = new ResizeObserver(() => {
  map?.invalidateSize({ pan: false })
  limit()
  if (props.still) fit()
  checkWhole()
  drawMarkers()
})
onBeforeUnmount(() => {
  resize.disconnect()
  map?.remove()
  map = undefined
})

watch(() => [props.version.id, props.render], () => {
  drawTiles()
  drawShade()
})
watch(
  () => [props.version.id, props.crop],
  () => {
    drawMask()
    limit()
    if (props.still) fit()
    checkWhole()
  },
)
watch(
  () => props.frame !== null,
  () => {
    drawMask()
    drawHandles()
    limit()
    fit()
  },
)
watch(
  () => props.frame,
  (now, before) => {
    if (!now || !before) return
    drawMask()
    placeHandles()
  },
)
watch(() => [props.markers, props.selected, props.moving, props.still?.magnify, props.still?.separate], drawMarkers)
watch(() => [props.lines, props.still?.magnify], drawLines)
watch(() => [props.references, props.selected], drawReferences)

defineExpose({
  /** The whole area again, after a change of the space around the map. */
  refit: () => {
    map?.invalidateSize({ pan: false })
    limit()
    fit()
  },
  /** Position under the crosshair. */
  center: () => {
    const c = map?.getCenter()
    return { x: c?.lng ?? 0, y: c?.lat ?? 0 }
  },
  /** Brings a point under the crosshair. */
  aim: (x: number, y: number) => map?.setView([y, x], Math.max(map.getZoom(), 3.5), { animate: false }),
  /** Centres a point in what the open sheet leaves visible. */
  show: (x: number, y: number) => {
    if (!map) return
    const zoom = Math.max(map.getZoom(), 3.5)
    // Below the plan on a phone, on its left on a computer.
    const shift: L.PointTuple = matchMedia('(min-width: 900px)').matches ? [-196, 0] : [0, map.getSize().y * 0.3]
    const point = map.project([y, x], zoom).add(shift)
    map.setView(map.unproject(point, zoom), zoom, { animate: false })
  },
  fit,
  whole,
})
</script>

<script lang="ts">
/** Last view of each plan, found again when coming back to it. */
const views = new Map<number, { center: L.LatLng; zoom: number }>()
</script>

<template>
  <!-- Not a class: Vue would remove those that Leaflet adds to this element. -->
  <div ref="box" class="map" :data-picking="picking || undefined" :style="{ '--magnify': still?.magnify ?? 1 }"></div>
</template>

<style scoped>
.map {
  width: 100%;
  height: 100%;
  background: var(--plan);
  /* The levels of Leaflet stay inside. */
  isolation: isolate;
  font: inherit;
}
.map[data-picking] {
  cursor: crosshair;
}
.map :deep(.plan-shade) {
  background: var(--plan-shade);
}
.map :deep(.plan-mask),
.map :deep(.plan-edge) {
  fill: var(--plan);
}
.map :deep(.plan-mask.choosing) {
  stroke: var(--accent);
}
.map :deep(.handle) {
  display: grid;
  place-items: center;
  cursor: move;
}
.map :deep(.handle span) {
  width: 24px;
  height: 24px;
  border: 3px solid var(--on-accent);
  border-radius: 50%;
  background: var(--accent);
  box-shadow: 0 0 0 2px var(--accent);
}
.map :deep(.marker-point) {
  border: 0;
  background: none;
}
.map :deep(.marker-point > .marker) {
  position: absolute;
  transform: translate(-50%, -50%) scale(var(--magnify));
}
.map :deep(.wire) {
  stroke: var(--link);
  stroke-opacity: 0.75;
}
/* Around a chosen device or an outage, the other links step back. */
.map :deep(.leaflet-wires-pane:has(.picked) .wire:not(.picked)) {
  opacity: 0.25;
}
.map :deep(.wire.cut) {
  stroke: var(--cut);
}
.map :deep(.wire.picked) {
  stroke: var(--accent);
  stroke-opacity: 1;
}
.map :deep(.wire.low) {
  stroke: var(--load-low);
}
.map :deep(.wire.mid) {
  stroke: var(--load-mid);
  stroke-opacity: 1;
}
.map :deep(.wire.high) {
  stroke: var(--load-high);
  stroke-opacity: 1;
}
.map :deep(.load) {
  position: absolute;
  padding: 0 5px;
  border: 2px solid var(--load-mid);
  border-radius: 9px;
  background: var(--surface);
  color: var(--text);
  font-size: 12px;
  font-weight: 700;
  line-height: 16px;
  white-space: nowrap;
  transform: translate(-50%, -50%) scale(var(--magnify));
}
.map :deep(.load.high) {
  border-color: var(--load-high);
}
.map :deep(.wire.cut.picked) {
  stroke: var(--cut);
}
.map :deep(.reference) {
  position: absolute;
  top: calc(20px + var(--rank) * 30px);
  padding: 2px 8px;
  border: 1px solid var(--link);
  border-radius: 12px;
  background: var(--surface);
  color: var(--text);
  font-size: 12px;
  line-height: 20px;
  white-space: nowrap;
  cursor: pointer;
  transform: translateX(-50%);
}
/* A finger needs more than what is drawn. */
.map :deep(.reference)::before {
  position: absolute;
  inset: -3px -6px;
  content: '';
}
.map :deep(.leaflet-bar a) {
  width: 44px;
  height: 44px;
  line-height: 44px;
  background: var(--surface);
  border-color: var(--border-soft);
  color: var(--text);
}
</style>
