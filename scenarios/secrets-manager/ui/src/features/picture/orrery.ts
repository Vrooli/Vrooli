import { arrangeLabels } from "./labels";
import { motion } from "./motion";
import * as T from "three";
import type { PictureModel, PictureDoor } from "./picture";
import { starDoors } from "./picture";
import { wilderness, type World } from "./worlds";

// The orthographic camera and the HTML buttons share a 100 × 100 plane.
// Build one instanced draw call per primitive, even for 240 doors.
export function renderWorlds(
  canvas: HTMLCanvasElement,
  model: PictureModel,
  worlds: World[],
  closeUp = false,
) {
  const renderer = new T.WebGLRenderer({
    canvas,
    antialias: true,
    alpha: true,
  });
  const scene = new T.Scene();
  const camera = new T.OrthographicCamera(-50, 50, 50, -50, 0.1, 300);
  camera.position.z = 150;
  const light = new T.DirectionalLight(0xfff4df, 2.15);
  light.position.set(-4, 7, 5);
  scene.add(light, new T.HemisphereLight(0xfffaff, 0x9fcaff, 1.95));
  const shapes = {
    ball: new T.SphereGeometry(1, 32, 22),
    bead: new T.SphereGeometry(1, 10, 8),
    box: new T.BoxGeometry(1, 1, 1),
    cone: new T.ConeGeometry(1, 1, 14),
    ring: new T.TorusGeometry(1, 0.038, 8, 64),
    disk: new T.CylinderGeometry(1, 1, 1, 24),
  };
  type Kind = keyof typeof shapes;
  const batches = new Map<Kind, { color: string; matrix: T.Matrix4 }[]>();
  const pivots: {
    object: T.Object3D;
    tilt: number;
    latitude: number;
    spin: number;
    y: number;
    phase: number;
    hover: number;
  }[] = [];
  const animated: {
    mesh: T.InstancedMesh;
    index: number;
    matrix: T.Matrix4;
  }[] = [];

  function animate(object: T.Object3D, phase: number, hover: number, spin = 0) {
    pivots.push({
      object,
      latitude: object.rotation.x,
      spin,
      tilt: object.rotation.z,
      y: object.position.y,
      phase,
      hover,
    });
  }
  function part(parent: T.Object3D, x: number, y: number, z: number, rx = 0, ry = 0, rz = 0) {
    const pivot = new T.Object3D();
    pivot.position.set(x, y, z);
    pivot.rotation.set(rx, ry, rz, "YXZ");
    parent.add(pivot);
    return pivot;
  }
  function add(
    parent: T.Object3D,
    kind: Kind,
    color: string,
    x: number,
    y: number,
    z: number,
    w: number,
    h = w,
    d = w,
    rx = 0,
  ) {
    const obj = part(parent, x, y, z, rx);
    obj.scale.set(w, h, d);
    obj.updateWorldMatrix(true, false);
    const group = batches.get(kind) ?? [];
    group.push({ color, matrix: obj.matrixWorld });
    batches.set(kind, group);
  }
  const ivory = "#fff6df",
    ink = "#123b4a",
    pine = "#1ba18b",
    orange = "#ff813b";
  const palette = ["#c36250", "#375180", "#267970", "#9f67a3", "#2a9cca", "#445565"];
  const winter = [11, 0, 1].includes(new Date().getMonth());
  function door(p: T.Object3D, shape: PictureDoor["shape"], color: string, ring = false, inside = false, attention = false) {
    if (shape === "wide") p.scale.multiply(new T.Vector3(1.4, 0.65, 1));
    for (const edge of [true, false]) {
      const c = edge ? ivory : inside ? "#ffdf55" : color,
        r = edge ? 0.51 : 0.39;
      add(p, "box", c, 0, 0.48, edge ? 0 : 0.08, r * 2, 0.98, 0.17);
      if (shape === "arched") add(p, "bead", c, 0, 0.94, edge ? 0 : 0.08, r, r, 0.15);
    }
    if (inside) {
      const leaf = part(p, -0.39, 0, 0.17, 0, -1.13);
      add(leaf, "box", color, 0.38, 0.49, 0, 0.76, 0.98, 0.1);
      add(leaf, "bead", ivory, 0.65, 0.49, 0.08, 0.065);
      add(p, "box", "#ffdf55", 0, 0.05, 0.41, 0.78, 0.04, 0.76);
    } else add(p, "bead", ivory, 0.22, 0.47, 0.18, 0.065);
    add(p, "box", ivory, 0, 0.02, 0.2, 1.15, 0.08, 0.42);
    if (shape === "folded") add(p, "box", ivory, 0.31, 0.88, 0.19, 0.22, 0.22, 0.04);
    if (ring) add(p, "bead", "#ef4422", 0.55, 0.59, 0.16, 0.18);
    // An informational status flag, marked on the door itself. It is a display
    // cue only: nothing here rotates, purges or deletes the credential.
    if (attention) add(p, "bead", "#f2c14e", -0.55, 0.59, 0.16, 0.19);
  }
  // Landmarks grow with completed work. They never change permissions.
  function landmark(p: T.Object3D, index: number, working: boolean) {
    const base = part(p, 0, 0, 0, -1.09, 1.35 + index * 1.42);
    const site = part(base, 0, 0, 0.97, 1.57);
    const roof = "#b04c34";
    add(site, "disk", ivory, 0, 0.28, 0, 0.155, 0.6, 0.155);
    if (index === 0) {
      add(site, "disk", roof, 0, 0.31, 0, 0.16, 0.13, 0.16);
      add(site, "disk", working ? "#ffdf55" : ink, 0, 0.64, 0, 0.13, 0.14, 0.13);
      add(site, "cone", roof, 0, 0.79, 0, 0.2, 0.19, 0.2);
    } else if (index === 1) {
      add(site, "cone", roof, 0, 0.66, 0, 0.23, 0.23, 0.23);
      const hub = part(site, 0, 0.49, 0.2, 0, 0, 0.48);
      for (let i = 0; i < 4; i++) {
        const blade = part(hub, 0, 0, 0, 0, 0, (i * Math.PI) / 2);
        add(blade, "box", ivory, 0, 0.21, 0, 0.105, 0.41, 0.05);
      }
      add(hub, "bead", ink, 0, 0, 0.05, 0.08);
    } else if (index === 2) {
      add(site, "bead", pine, 0, 0.58, 0, 0.17, 0.15, 0.17);
      add(site, "disk", pine, 0, 0.2, 0, 0.16, 0.045, 0.16);
    } else {
      const tube = part(site, 0, 0.6, 0, 0, 0, -1.05);
      add(tube, "disk", ink, 0, 0, 0, 0.115, 0.7, 0.115);
      add(tube, "disk", ivory, 0, 0.3, 0, 0.15, 0.1, 0.15);
    }
  }
  function visitor(p: T.Object3D, c: string) {
    add(p, "bead", c, 0, 0.38, 0, 0.34, 0.48, 0.34);
    for (const sign of [-1, 1]) {
      add(p, "cone", c, sign * 0.22, 0.81, 0, 0.14, 0.42, 0.13);
      add(p, "bead", ivory, sign * 0.13, 0.59, 0.28, 0.125);
      add(p, "bead", ink, sign * 0.13, 0.59, 0.385, 0.062);
      add(p, "bead", ink, sign * 0.12, 0, 0, 0.082);
    }
  }

  const root = new T.Group(),
    sun = part(root, 0, 0, 0, 0.48);
  const radius = closeUp ? 21 : 10;
  animate(sun, 0, 0.38);
  sun.scale.setScalar(radius);
  add(sun, "ball", orange, 0, 0, 0, 1);
  const front = part(sun, 0, -0.18, 1);
  front.scale.setScalar(0.44);
  door(front, "arched", "#116774");
  if (winter) add(front, "ring", pine, 0, 0.7, 0.22, 0.26);
  const doors = starDoors(model).slice(0, 240);
  const rows = Math.max(1, Math.ceil(Math.sqrt(doors.length / 3)));
  let i = 0;
  for (let row = 0; row < rows; row++) {
    const lat = 0.22 + (row * 1.21) / rows,
      count = Math.min(doors.length - i, Math.ceil((doors.length * 1.32 * Math.cos(lat)) / rows));
    const size = Math.min(0.32, 0.9 / rows, (5 * Math.cos(lat)) / count);
    for (let j = 0; j < count; j++) {
      const p = part(sun, 0, 0, 0, -lat, (j * 2 * Math.PI) / count + row * 0.27);
      const hinge = part(p, 0, 0, 0.99);
      hinge.scale.setScalar(size);
      door(hinge, doors[i]?.shape ?? "arched", palette[i % palette.length] ?? pine, false, false, Boolean(doors[i]?.attention));
      i++;
    }
  }
  if (model.train.length) {
    for (const r of [1.39, 1.55]) add(sun, "ring", "#975333", 0, -0.65, 0, r, r, r, Math.PI / 2);
    const train = part(sun, 0, 0, 0);
    animate(train, 0, 0, 0.00055);
    for (let k = 0; k < Math.min(14, model.train.length); k++) {
      const p = part(train, 0, 0, 0, 0, (k - Math.min(14, model.train.length) / 2) * 0.3);
      add(p, "box", palette[k % 6] ?? pine, 0, -0.49, 1.47, 0.37, 0.32, 0.3);
      add(p, "box", ivory, 0, -0.32, 1.47, 0.4, 0.05, 0.35);
    }
  }
  // Satellites represent apps with an injection permission. Helpers are
  // smaller moons attached to their delegating agent.
  for (let k = 0; k < Math.min(10, model.apps?.length ?? 0); k++) {
    const angle = Math.PI * (0.19 + k * 0.2);
    const craft = part(root, (radius + 6) * Math.cos(angle), (radius + 6) * Math.sin(angle), 3, 0, 0, angle);
    add(craft, "box", ivory, 0, 0, 0, 1.3, 1.5, 1);
    for (const side of [-1, 1]) {
      add(craft, "box", ink, side * 1.6, 0, 0, 1.9, 0.94, 0.36);
      add(craft, "box", "#8fc6eb", side * 1.6, 0, 0.21, 1.65, 0.76, 0.08);
    }
  }
  // Bare worlds are explorable scenery, never agent identities.
  const landscapes = [
    ["#5184bf", "#98dece"],
    ["#ae7bc5", "#edbdff"],
    ["#318d93", "#89ddc0"],
    ["#d59458", "#ffe1a2"],
    ["#b96255", "#e69874"],
    ["#6681bb", "#bad9ff"],
    ["#5b9c9b", "#a2dcbf"],
  ] as const;
  for (const { slot, x, y } of closeUp ? [] : wilderness(worlds)) {
    const [base, accent] = landscapes[slot] ?? landscapes[0];
    const globe = part(root, x - 50, 50 - y, 0, 0.36, 0, slot % 2 ? -0.32 : 0.27);
    globe.scale.setScalar([4.5, 4.7, 4, 5, 3.4, 3.6, 4.1][slot] ?? 4);
    animate(globe, slot * 1.7, 0.65, 0.00032 + slot * 0.00003);
    add(globe, "ball", base, 0, 0, 0, 1);
    if (slot === 1 || slot === 3) {
      add(globe, "ball", ivory, 1.75, 0.34, 0, 0.13);
      add(globe, "ball", accent, -1.82, -0.27, 0, 0.09);
      for (const r of [1.3, 1.42, 1.57]) add(globe, "ring", accent, 0, 0, 0, r, r, r, Math.PI / 2);
      for (const lat of [-0.42, -0.26, 0.19, 0.51]) {
        const r = Math.sqrt(1 - lat * lat);
        add(globe, "disk", accent, 0, lat, 0, r, 0.085, r);
      }
    } else {
      for (let k = 0; k < 12; k++) {
        const patch = part(globe, 0, 0, 0, Math.sin(k * 4 + slot) * 0.83, k * 2.4 + slot);
        add(patch, "bead", accent, 0, 0, 0.96, 0.18 + (k % 3) * 0.12, 0.17, 0.085);
      }
      if (slot === 0 || slot === 5) {
        add(globe, "ball", ivory, 0, 0.87, 0, 0.53, 0.17, 0.53);
        add(globe, "ball", ivory, 0, -0.9, 0, 0.48, 0.15, 0.48);
      }
      if (slot === 2 || slot === 6) {
        for (let n = 0; n < 10; n++) {
          const ridge = part(globe, 0, 0, 0, -0.3 - 0.28 * Math.sin(n * 4), n * 0.63);
          const peak = part(ridge, 0, 0, 1, Math.PI / 2);
          add(peak, "cone", accent, 0, 0.06, 0, 0.18, 0.38, 0.18);
          add(peak, "cone", ivory, 0, 0.2, 0, 0.07, 0.13, 0.07);
        }
      }
      if (slot % 2 === 0) add(globe, "bead", ivory, -1.34, 0.73, 0.2, 0.19);
    }
  }
  for (const world of worlds) {
    const { x, y, r, color, planet } = world;
    const p = part(root, x - 50, 50 - y, planet.kind === "rocket" ? 9 : 0, 0.54);
    p.scale.setScalar(r);
    if (planet.kind !== "stopped") animate(p, x, 0.46);
    for (let k = 0; k < Math.min(5, planet.helpers?.length ?? 0); k++) {
      const angle = k * 0.44 + 0.29;
      add(p, "bead", color, Math.cos(angle) * 1.49, Math.sin(angle) * 1.49, 0.18, 0.19);
    }
    if (planet.kind === "rocket") {
      add(p, "ball", ivory, 0, 0, 0, 0.52, 1, 0.52);
      add(p, "cone", color, 0, 0.88, 0, 0.42, 0.78, 0.42);
      add(p, "bead", ink, 0, 0.18, 0.47, 0.25);
      add(p, "cone", orange, 0, -0.89, 0, 0.41, 0.66, 0.41);
    } else {
      add(p, "ball", color, 0, 0, 0, 1);
      add(p, "ring", "#ffcb83", 0, 0.49, 0, 0.88, 0.88, 0.88, Math.PI / 2);
      for (let k = 0; k < 10; k++) {
        const pivot = part(p, 0, 0, 0, -0.33, k * 0.63);
        const t = part(pivot, 0, 0, 1, 1.57);
        add(t, "disk", "#915642", 0, 0.1, 0, 0.034, 0.27, 0.034);
        add(t, "bead", k % 2 ? pine : "#438352", 0, 0.28, 0, 0.12, 0.19, 0.12);
        if (winter) add(t, "bead", ivory, 0, 0.39, 0, 0.11, 0.1, 0.11);
      }
      for (let k = 0; k < Math.min(4, 1 + (planet.finishedJobs ?? 0)); k++) {
        landmark(p, k, planet.kind !== "stopped" && planet.doors.some((d) => d.inside));
      }
      const n = Math.min(7, planet.doors.length);
      for (let k = 0; k < n; k++) {
        const pivot = part(p, 0, 0, 0, 0, (k * Math.PI * 2) / n);
        const d = part(pivot, 0, 0.67, 0.73);
        d.scale.setScalar(0.4);
        door(
          d,
          planet.doors[k]?.shape ?? "arched",
          palette[k % 6] ?? pine,
          planet.doors[k]?.rings,
          planet.doors[k]?.inside,
        );
      }
      if (!planet.asking && planet.kind !== "stopped") {
        const v = part(p, 0, 1, 0);
        v.scale.setScalar(0.59);
        visitor(v, color);
      }
    }
    if (planet.asking) {
      const ship = part(root, (x - 50) * 0.59, (50 - y) * 0.59, 12, 0.54);
      ship.scale.setScalar(r * 0.53);
      animate(ship, y, 1.15);
      add(ship, "disk", ivory, 0, 0, 0, 1, 0.16, 1);
      add(ship, "bead", color, 0, 0.05, 0, 0.97, 0.26, 0.97);
      visitor(part(ship, 0, 0.24, 0), color);
    }
  }
  const material = new T.MeshStandardMaterial({ roughness: 0.75 });
  for (const [key, instances] of batches) {
    const mesh = new T.InstancedMesh(shapes[key], material, instances.length);
    instances.forEach(({ color, matrix }, idx) => {
      animated.push({ mesh, index: idx, matrix });
      mesh.setMatrixAt(idx, matrix);
      mesh.setColorAt(idx, new T.Color(color));
    });
    scene.add(mesh);
  }
  const draw = () => {
    if (document.hidden || !canvas.clientWidth) return;
    const side = Math.min(
      1600,
      canvas.clientWidth * Math.max(stage.hasAttribute("data-focused") ? 3 : 1, window.devicePixelRatio),
    );
    renderer.setSize(side, side, false);
    renderer.render(scene, camera);
  };
  const stage = canvas.closest<HTMLElement>(".cosmos") ?? canvas;
  stage.style.setProperty("--orbit", "0rad");
  let angle = 0;
  let place = arrangeLabels(stage, canvas.clientWidth, worlds);
  const controller = motion(stage, (now, yaw, pitch) => {
    const focused = stage.hasAttribute("data-focused");
    angle = closeUp ? 0 : now * 0.000058 + yaw * 0.56;
    stage.style.setProperty("--orbit", angle + "rad");
    place(angle);
    for (const { object, tilt, latitude, y, phase, hover, spin } of pivots) {
      const train = object.parent === sun;
      object.position.y = y + Math.sin(now / 880 + phase) * hover;
      object.rotation.order = "ZXY";
      object.rotation.z = tilt + (train ? 0 : angle) + 0.06 * Math.sin(now / 1250 + phase);
      object.rotation.x = latitude + (train ? 0 : pitch + 0.08 * Math.sin(now / 1080 + phase));
      object.rotation.y =
        now * spin +
        (train ? 0 : yaw * (focused || closeUp ? 1 : 0.35) + 0.22 * Math.sin(now / 1520 + phase));
    }
    root.updateMatrixWorld(true);
    for (const { mesh, index, matrix } of animated) {
      mesh.setMatrixAt(index, matrix);
      mesh.instanceMatrix.needsUpdate = true;
    }
    renderer.render(scene, camera);
  });
  const resize = () => {
    place = arrangeLabels(stage, canvas.clientWidth, worlds);
    place(angle);
    draw();
    controller.resume();
  };
  const observer = new ResizeObserver(resize);
  observer.observe(canvas);
  stage.querySelectorAll(".sky-label").forEach((label) => observer.observe(label));
  const zoom = new MutationObserver(draw);
  zoom.observe(stage, { attributes: true, attributeFilter: ["data-focused"] });
  document.addEventListener("visibilitychange", resize);
  resize();
  return () => {
    observer.disconnect();
    zoom.disconnect();
    controller.dispose();
    document.removeEventListener("visibilitychange", resize);
    material.dispose();
    Object.values(shapes).forEach((g) => g.dispose());
    scene.children.forEach((m) => {
      if (m instanceof T.InstancedMesh) m.dispose();
    });
    renderer.dispose();
  };
}
