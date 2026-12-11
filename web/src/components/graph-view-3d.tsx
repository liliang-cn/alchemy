import { forwardRef, useEffect, useImperativeHandle, useMemo, useRef } from "react"
import * as THREE from "three"
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js"

import type { Mark, Selection } from "@/components/graph-view"
import type { Producer } from "@/lib/api"
import type { GEdge, GNode, Model } from "@/lib/graph"

export interface GraphHandle {
  fit: () => void
  zoomIn: () => void
  zoomOut: () => void
  focusNode: (id: string) => void
}

interface Props {
  model: Model
  selection: Selection
  onSelect: (s: Selection) => void
  marks: Map<string, Mark>
  activeTypes?: Set<string>
  focusNeighbors?: boolean
}

interface Vec3 {
  x: number
  y: number
  z: number
}

interface LayoutNode extends Vec3 {
  vx: number
  vy: number
  vz: number
  node: GNode
}

function isDarkTheme(): boolean {
  return document.documentElement.getAttribute("data-theme") === "dark"
}

function producerHex(p?: Producer, dark = false): number {
  if (p === "PRODUCER_LLM_EXTRACT") return dark ? 0xf59e0b : 0xd97706
  if (p === "PRODUCER_HUMAN") return dark ? 0x34d399 : 0x059669
  if (p) return dark ? 0x60a5fa : 0x2563eb
  return dark ? 0x94a3b8 : 0x64748b
}

function compute3DLayout(nodes: GNode[], edges: GEdge[], cache: Map<string, Vec3>): Map<string, Vec3> {
  const layout: LayoutNode[] = nodes.map((n, i) => {
    const prev = cache.get(n.id)
    if (prev) return { ...prev, vx: 0, vy: 0, vz: 0, node: n }
    // Deterministic Fibonacci sphere seed so graphs settle cleanly and reproducibly.
    const phi = Math.acos(1 - (2 * (i + 0.5)) / Math.max(1, nodes.length))
    const theta = Math.PI * (1 + Math.sqrt(5)) * i
    const r = 42 + Math.cbrt(nodes.length) * 16
    return {
      x: r * Math.sin(phi) * Math.cos(theta),
      y: r * Math.cos(phi) * 0.75,
      z: r * Math.sin(phi) * Math.sin(theta),
      vx: 0,
      vy: 0,
      vz: 0,
      node: n,
    }
  })

  const known = nodes.length > 0 && nodes.every((n) => cache.has(n.id))
  const byId = new Map(layout.map((l) => [l.node.id, l]))
  const pairs: [LayoutNode, LayoutNode][] = []
  for (const e of edges) {
    const a = byId.get(e.from)
    const b = byId.get(e.to)
    if (a && b && a !== b) pairs.push([a, b])
  }

  if (!known && layout.length > 1) {
    const iters = Math.min(220, Math.max(90, 260 - layout.length))
    const targetDist = 52
    const repulse = 1900
    for (let step = 0; step < iters; step++) {
      const alpha = 1 - step / iters
      // Pairwise repulsion
      for (let i = 0; i < layout.length; i++) {
        const a = layout[i]
        for (let j = i + 1; j < layout.length; j++) {
          const b = layout[j]
          let dx = b.x - a.x
          let dy = b.y - a.y
          let dz = b.z - a.z
          const d2 = dx * dx + dy * dy + dz * dz + 1
          const d = Math.sqrt(d2)
          const f = (repulse / d2) * alpha
          dx /= d
          dy /= d
          dz /= d
          a.vx -= dx * f
          a.vy -= dy * f
          a.vz -= dz * f
          b.vx += dx * f
          b.vy += dy * f
          b.vz += dz * f
        }
      }
      // Spring attraction along edges
      for (const [a, b] of pairs) {
        const dx = b.x - a.x
        const dy = b.y - a.y
        const dz = b.z - a.z
        const d = Math.sqrt(dx * dx + dy * dy + dz * dz) || 1
        const f = (d - targetDist) * 0.045 * alpha
        const nx = dx / d
        const ny = dy / d
        const nz = dz / d
        a.vx += nx * f
        a.vy += ny * f
        a.vz += nz * f
        b.vx -= nx * f
        b.vy -= ny * f
        b.vz -= nz * f
      }
      // Gentle center pull + damping
      for (const n of layout) {
        n.vx = (n.vx - n.x * 0.008 * alpha) * 0.78
        n.vy = (n.vy - n.y * 0.008 * alpha) * 0.78
        n.vz = (n.vz - n.z * 0.008 * alpha) * 0.78
        n.x += n.vx
        n.y += n.vy
        n.z += n.vz
      }
    }
  }

  const out = new Map<string, Vec3>()
  for (const l of layout) {
    const p = { x: l.x, y: l.y, z: l.z }
    cache.set(l.node.id, p)
    out.set(l.node.id, p)
  }
  return out
}

function makeLabelSprite(title: string, subtitle: string, dark: boolean, emphasized: boolean): THREE.Sprite {
  const canvas = document.createElement("canvas")
  const dpr = 2
  const w = 320
  const h = 76
  canvas.width = w * dpr
  canvas.height = h * dpr
  const ctx = canvas.getContext("2d")!
  ctx.scale(dpr, dpr)
  ctx.clearRect(0, 0, w, h)

  ctx.textAlign = "center"
  ctx.textBaseline = "middle"

  const label = title.length > 26 ? title.slice(0, 25) + "…" : title
  ctx.font = `${emphasized ? "600" : "500"} 17px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif`
  ctx.lineWidth = 4
  ctx.strokeStyle = dark ? "rgba(14,16,21,0.92)" : "rgba(248,250,252,0.96)"
  ctx.strokeText(label, w / 2, subtitle ? 28 : 38)
  ctx.fillStyle = dark ? "#f4f4f5" : "#0f172a"
  ctx.fillText(label, w / 2, subtitle ? 28 : 38)

  if (subtitle) {
    ctx.font = `500 12px ui-monospace, SFMono-Regular, Menlo, monospace`
    ctx.lineWidth = 3
    ctx.strokeText(subtitle, w / 2, 50)
    ctx.fillStyle = dark ? "#a1a1aa" : "#64748b"
    ctx.fillText(subtitle, w / 2, 50)
  }

  const tex = new THREE.CanvasTexture(canvas)
  tex.minFilter = THREE.LinearFilter
  tex.generateMipmaps = false
  const mat = new THREE.SpriteMaterial({ map: tex, transparent: true, depthWrite: false })
  const sprite = new THREE.Sprite(mat)
  sprite.scale.set(28, 6.65, 1)
  return sprite
}

export const GraphView3D = forwardRef<GraphHandle, Props>(function GraphView3D(
  { model, selection, onSelect, marks, activeTypes, focusNeighbors },
  ref,
) {
  const containerRef = useRef<HTMLDivElement>(null)
  const posCache = useRef(new Map<string, Vec3>())
  const onSelectRef = useRef(onSelect)
  onSelectRef.current = onSelect

  const positions = useMemo(() => compute3DLayout(model.nodes, model.edges, posCache.current), [model])

  const neighborSet = useMemo(() => {
    if (!selection) return null
    const set = new Set<string>()
    if (selection.kind === "node") {
      set.add(selection.id)
      for (const e of model.edges) {
        if (e.from === selection.id) set.add(e.to)
        if (e.to === selection.id) set.add(e.from)
      }
    } else {
      const edge = model.edges.find((e) => e.id === selection.id)
      if (edge) {
        set.add(edge.from)
        set.add(edge.to)
      }
    }
    return set
  }, [model.edges, selection])

  // Animation target for smooth camera focus flight.
  const flyRef = useRef<{ target: THREE.Vector3; camPos: THREE.Vector3; active: boolean }>({
    target: new THREE.Vector3(),
    camPos: new THREE.Vector3(0, 40, 180),
    active: false,
  })
  const controlsRef = useRef<OrbitControls | null>(null)
  const cameraRef = useRef<THREE.PerspectiveCamera | null>(null)

  const flyToAll = () => {
    const vals = [...positions.values()]
    if (!vals.length) return
    const box = new THREE.Box3()
    for (const p of vals) box.expandByPoint(new THREE.Vector3(p.x, p.y, p.z))
    const center = box.getCenter(new THREE.Vector3())
    const sphere = box.getBoundingSphere(new THREE.Sphere())
    const dist = Math.max(95, sphere.radius * 2.7)
    flyRef.current = {
      target: center,
      camPos: new THREE.Vector3(center.x + dist * 0.25, center.y + dist * 0.32, center.z + dist),
      active: true,
    }
  }

  const flyToNode = (id: string) => {
    const p = positions.get(id)
    const cam = cameraRef.current
    if (!p || !cam) return
    const target = new THREE.Vector3(p.x, p.y, p.z)
    const dir = cam.position.clone().sub(target)
    if (dir.lengthSq() < 1) dir.set(0.3, 0.35, 1)
    dir.normalize().multiplyScalar(68)
    flyRef.current = { target, camPos: target.clone().add(dir), active: true }
  }

  useImperativeHandle(ref, () => ({
    fit: flyToAll,
    zoomIn: () => {
      const cam = cameraRef.current
      const ctrl = controlsRef.current
      if (!cam || !ctrl) return
      const offset = cam.position.clone().sub(ctrl.target).multiplyScalar(0.75)
      flyRef.current = { target: ctrl.target.clone(), camPos: ctrl.target.clone().add(offset), active: true }
    },
    zoomOut: () => {
      const cam = cameraRef.current
      const ctrl = controlsRef.current
      if (!cam || !ctrl) return
      const offset = cam.position.clone().sub(ctrl.target).multiplyScalar(1.35)
      flyRef.current = { target: ctrl.target.clone(), camPos: ctrl.target.clone().add(offset), active: true }
    },
    focusNode: flyToNode,
  }))

  // Auto-fly camera whenever a node is selected.
  useEffect(() => {
    if (selection?.kind === "node") {
      flyToNode(selection.id)
    }
  }, [selection])

  // Main Three.js scene lifecycle.
  const sceneObjectsRef = useRef<{
    scene: THREE.Scene
    renderer: THREE.WebGLRenderer
    grid: THREE.GridHelper
    graphGroup: THREE.Group
    nodeMeshes: Map<string, { mesh: THREE.Mesh; ring: THREE.Mesh; label: THREE.Sprite; node: GNode }>
    edgeItems: { line: THREE.Line; cone: THREE.Mesh; edge: GEdge }[]
    disposables: { dispose: () => void }[]
  } | null>(null)

  useEffect(() => {
    const el = containerRef.current
    if (!el) return

    const dark = isDarkTheme()
    const scene = new THREE.Scene()
    scene.background = new THREE.Color(dark ? 0x0e1015 : 0xf8fafc)

    const camera = new THREE.PerspectiveCamera(46, Math.max(1, el.clientWidth) / Math.max(1, el.clientHeight), 0.5, 4000)
    camera.position.set(30, 52, 165)
    cameraRef.current = camera

    const renderer = new THREE.WebGLRenderer({ antialias: true, powerPreference: "high-performance" })
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2))
    renderer.setSize(el.clientWidth, el.clientHeight)
    el.appendChild(renderer.domElement)

    const controls = new OrbitControls(camera, renderer.domElement)
    controls.enableDamping = true
    controls.dampingFactor = 0.08
    controls.minDistance = 24
    controls.maxDistance = 900
    controlsRef.current = controls

    // Stop flight animation the instant the user grabs the camera.
    const onControlStart = () => {
      flyRef.current.active = false
    }
    controls.addEventListener("start", onControlStart)

    // Bright daylight lighting so light mode looks crisp and airy.
    const hemi = new THREE.HemisphereLight(0xffffff, dark ? 0x1e293b : 0xe2e8f0, 1.35)
    scene.add(hemi)
    const dir = new THREE.DirectionalLight(0xffffff, 0.9)
    dir.position.set(80, 140, 100)
    scene.add(dir)

    const grid = new THREE.GridHelper(360, 24, dark ? 0x27272a : 0xe2e8f0, dark ? 0x1c1e26 : 0xedf2f7)
    grid.position.y = -70
    scene.add(grid)

    const graphGroup = new THREE.Group()
    scene.add(graphGroup)

    const state = {
      scene,
      renderer,
      grid,
      graphGroup,
      nodeMeshes: new Map<string, { mesh: THREE.Mesh; ring: THREE.Mesh; label: THREE.Sprite; node: GNode }>(),
      edgeItems: [] as { line: THREE.Line; cone: THREE.Mesh; edge: GEdge }[],
      disposables: [] as { dispose: () => void }[],
    }
    sceneObjectsRef.current = state

    // Observe light/dark theme toggle on <html>.
    const mo = new MutationObserver(() => {
      const d = isDarkTheme()
      scene.background = new THREE.Color(d ? 0x0e1015 : 0xf8fafc)
    })
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] })

    // Resize handling
    const ro = new ResizeObserver(([entry]) => {
      const w = Math.max(1, entry.contentRect.width)
      const h = Math.max(1, entry.contentRect.height)
      camera.aspect = w / h
      camera.updateProjectionMatrix()
      renderer.setSize(w, h)
    })
    ro.observe(el)

    // Pointer click raycasting
    const raycaster = new THREE.Raycaster()
    const pointer = new THREE.Vector2()
    let downPos = { x: 0, y: 0 }

    const onPointerDown = (ev: PointerEvent) => {
      downPos = { x: ev.clientX, y: ev.clientY }
    }
    const onPointerUp = (ev: PointerEvent) => {
      if (Math.hypot(ev.clientX - downPos.x, ev.clientY - downPos.y) > 5) return
      const rect = renderer.domElement.getBoundingClientRect()
      pointer.x = ((ev.clientX - rect.left) / rect.width) * 2 - 1
      pointer.y = -((ev.clientY - rect.top) / rect.height) * 2 + 1
      raycaster.setFromCamera(pointer, camera)
      const meshes = [...state.nodeMeshes.values()].map((x) => x.mesh)
      const hits = raycaster.intersectObjects(meshes, false)
      if (hits.length > 0) {
        const id = hits[0].object.userData.nodeId as string
        onSelectRef.current({ kind: "node", id })
      } else {
        onSelectRef.current(null)
      }
    }
    const onPointerMove = (ev: PointerEvent) => {
      const rect = renderer.domElement.getBoundingClientRect()
      pointer.x = ((ev.clientX - rect.left) / rect.width) * 2 - 1
      pointer.y = -((ev.clientY - rect.top) / rect.height) * 2 + 1
      raycaster.setFromCamera(pointer, camera)
      const meshes = [...state.nodeMeshes.values()].map((x) => x.mesh)
      const hits = raycaster.intersectObjects(meshes, false)
      renderer.domElement.style.cursor = hits.length > 0 ? "pointer" : "grab"
    }

    renderer.domElement.addEventListener("pointerdown", onPointerDown)
    renderer.domElement.addEventListener("pointerup", onPointerUp)
    renderer.domElement.addEventListener("pointermove", onPointerMove)

    let raf = 0
    const tick = () => {
      raf = requestAnimationFrame(tick)
      if (flyRef.current.active) {
        camera.position.lerp(flyRef.current.camPos, 0.1)
        controls.target.lerp(flyRef.current.target, 0.1)
        if (camera.position.distanceTo(flyRef.current.camPos) < 0.4 && controls.target.distanceTo(flyRef.current.target) < 0.4) {
          flyRef.current.active = false
        }
      }
      controls.update()
      renderer.render(scene, camera)
    }
    tick()

    return () => {
      cancelAnimationFrame(raf)
      mo.disconnect()
      ro.disconnect()
      controls.removeEventListener("start", onControlStart)
      controls.dispose()
      renderer.domElement.removeEventListener("pointerdown", onPointerDown)
      renderer.domElement.removeEventListener("pointerup", onPointerUp)
      renderer.domElement.removeEventListener("pointermove", onPointerMove)
      for (const d of state.disposables) d.dispose()
      renderer.dispose()
      if (renderer.domElement.parentNode === el) el.removeChild(renderer.domElement)
      sceneObjectsRef.current = null
    }
  }, [])

  // Rebuild graph meshes whenever model, marks, selection or filters change.
  useEffect(() => {
    const state = sceneObjectsRef.current
    if (!state) return

    while (state.graphGroup.children.length > 0) {
      state.graphGroup.remove(state.graphGroup.children[0])
    }
    for (const d of state.disposables) d.dispose()
    state.disposables.length = 0
    state.nodeMeshes.clear()
    state.edgeItems.length = 0

    const dark = isDarkTheme()
    const sphereGeo = new THREE.SphereGeometry(4.4, 24, 24)
    const ringGeo = new THREE.RingGeometry(5.6, 6.8, 32)
    const coneGeo = new THREE.ConeGeometry(1.4, 4.2, 10)
    state.disposables.push(sphereGeo, ringGeo, coneGeo)

    const typeFilterOn = !!activeTypes && activeTypes.size > 0
    const isNodeDimmed = (n: GNode) => {
      if (marks.get(n.id) === "rejected") return true
      if (typeFilterOn && !activeTypes.has(n.type || "untyped")) return true
      if (focusNeighbors && neighborSet && !neighborSet.has(n.id)) return true
      return false
    }

    // Nodes
    for (const n of model.nodes) {
      const p = positions.get(n.id) ?? { x: 0, y: 0, z: 0 }
      const sel = selection?.kind === "node" && selection.id === n.id
      const dimmed = isNodeDimmed(n)
      const col = producerHex(n.producer, dark)
      const mat = new THREE.MeshStandardMaterial({
        color: col,
        roughness: 0.32,
        metalness: 0.08,
        transparent: dimmed,
        opacity: dimmed ? 0.18 : 1,
        emissive: sel ? col : 0x000000,
        emissiveIntensity: sel ? 0.35 : 0,
      })
      state.disposables.push(mat)

      const mesh = new THREE.Mesh(sphereGeo, mat)
      mesh.position.set(p.x, p.y, p.z)
      if (sel) mesh.scale.setScalar(1.28)
      mesh.userData = { nodeId: n.id }
      state.graphGroup.add(mesh)

      const ringColor = sel ? (dark ? 0xffffff : 0x0f172a) : marks.get(n.id) === "open" ? 0xf59e0b : col
      const ringMat = new THREE.MeshBasicMaterial({
        color: ringColor,
        side: THREE.DoubleSide,
        transparent: true,
        opacity: sel ? 0.9 : marks.get(n.id) === "open" ? 0.75 : dimmed ? 0.08 : 0.25,
      })
      state.disposables.push(ringMat)
      const ring = new THREE.Mesh(ringGeo, ringMat)
      ring.position.set(p.x, p.y, p.z)
      ring.rotation.x = Math.PI / 2
      if (sel) ring.scale.setScalar(1.25)
      state.graphGroup.add(ring)

      const label = makeLabelSprite(n.name, n.type, dark, sel)
      label.position.set(p.x, p.y - 8.5, p.z)
      ;(label.material as THREE.SpriteMaterial).opacity = dimmed ? 0.16 : 1
      state.disposables.push(label.material, (label.material as THREE.SpriteMaterial).map!)
      state.graphGroup.add(label)

      state.nodeMeshes.set(n.id, { mesh, ring, label, node: n })
    }

    // Edges
    const up = new THREE.Vector3(0, 1, 0)
    for (const e of model.edges) {
      const a = positions.get(e.from)
      const b = positions.get(e.to)
      if (!a || !b) continue
      const sel = selection?.kind === "edge" && selection.id === e.id
      const touchesSel = selection?.kind === "node" && (e.from === selection.id || e.to === selection.id)
      const dimmed =
        marks.get(e.id) === "rejected" ||
        (focusNeighbors && neighborSet && !(neighborSet.has(e.from) && neighborSet.has(e.to))) ||
        (typeFilterOn &&
          (!activeTypes.has(model.nodes.find((n) => n.id === e.from)?.type || "untyped") ||
            !activeTypes.has(model.nodes.find((n) => n.id === e.to)?.type || "untyped")))

      const start = new THREE.Vector3(a.x, a.y, a.z)
      const end = new THREE.Vector3(b.x, b.y, b.z)
      const dirVec = end.clone().sub(start)
      const len = dirVec.length()
      if (len < 1) continue
      const unit = dirVec.clone().divideScalar(len)
      const p1 = start.clone().addScaledVector(unit, 5.2)
      const p2 = end.clone().addScaledVector(unit, -6.5)

      const lineGeo = new THREE.BufferGeometry().setFromPoints([p1, p2])
      const edgeColor =
        sel || touchesSel
          ? dark
            ? 0xffffff
            : 0x0f172a
          : e.producer === "PRODUCER_LLM_EXTRACT"
            ? dark
              ? 0xf59e0b
              : 0xd97706
            : dark
              ? 0x475569
              : 0x94a3b8

      const lineMat = new THREE.LineBasicMaterial({
        color: edgeColor,
        transparent: true,
        opacity: dimmed ? 0.1 : sel || touchesSel ? 0.95 : 0.65,
      })
      state.disposables.push(lineGeo, lineMat)
      const line = new THREE.Line(lineGeo, lineMat)
      state.graphGroup.add(line)

      const coneMat = new THREE.MeshBasicMaterial({
        color: edgeColor,
        transparent: true,
        opacity: dimmed ? 0.1 : sel || touchesSel ? 0.95 : 0.75,
      })
      state.disposables.push(coneMat)
      const cone = new THREE.Mesh(coneGeo, coneMat)
      cone.position.copy(p2)
      cone.quaternion.setFromUnitVectors(up, unit)
      state.graphGroup.add(cone)

      if (sel || touchesSel) {
        const mid = p1.clone().add(p2).multiplyScalar(0.5)
        const edgeLabel = makeLabelSprite(e.type, "", dark, true)
        edgeLabel.scale.set(22, 5.2, 1)
        edgeLabel.position.set(mid.x, mid.y + 3.2, mid.z)
        state.disposables.push(edgeLabel.material, (edgeLabel.material as THREE.SpriteMaterial).map!)
        state.graphGroup.add(edgeLabel)
      }

      state.edgeItems.push({ line, cone, edge: e })
    }
  }, [model, positions, selection, marks, activeTypes, focusNeighbors, neighborSet])

  // Initial fit on first populated render.
  const fittedRef = useRef(false)
  useEffect(() => {
    if (!fittedRef.current && positions.size > 0) {
      fittedRef.current = true
      flyToAll()
    }
  }, [positions])

  return <div ref={containerRef} className="absolute inset-0 touch-none overflow-hidden select-none" />
})
