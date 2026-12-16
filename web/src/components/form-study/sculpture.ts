import {
  BufferGeometry,
  Curve,
  Float32BufferAttribute,
  Mesh,
  OrthographicCamera,
  Scene,
  ShaderMaterial,
  Vector3,
  WebGLRenderer,
} from "three";

// Three closed curves, sampled by arc length so the machined grooves have
// the same pitch around both straight stretches and tight bends.
class Spine extends Curve<Vector3> {
  constructor(private readonly shape: number) {
    super();
    this.arcLengthDivisions = 900;
  }

  getPoint(u: number, out = new Vector3()) {
    const t = Math.PI * 2 * u;
    const { sin, cos } = Math;
    if (this.shape === 0) {
      return out.set(sin(t) + 2 * sin(2 * t), cos(t) - 2 * cos(2 * t), -1.16 * sin(3 * t));
    }
    if (this.shape === 1) {
      return out.set(2.42 * cos(t), 2.42 * sin(t), 1.24 * sin(2 * t + 0.4));
    }
    return out.set(3.1 * cos(t), 1.7 * sin(2 * t), 1.32 * sin(t));
  }
}

// A bevel, the broad outside edge, then the return into the dark recess.
// Leaving the spine continuous avoids hundreds of individual draw calls.
const profile = [
  [0, 0.84, 0.17],
  [0.08, 0.85, 0.38],
  [0.17, 0.985, 0.92],
  [0.24, 1, 1],
  [0.76, 1, 1],
  [0.83, 0.985, 0.92],
  [0.92, 0.85, 0.38],
] as const;
const forms = [
  { ribs: 188, width: 0.68, height: 0.71, twist: 1, pose: [0.06, -0.09, -0.28] },
  { ribs: 154, width: 1.08, height: 0.59, twist: 1.5, pose: [-0.34, 0.52, 0.8] },
  { ribs: 158, width: 0.93, height: 0.84, twist: 1, pose: [0.38, -0.37, 0.64] },
];
const steps = 48;
const tau = 2 * Math.PI;
const rounded = (n: number) => Math.sign(n) * Math.abs(n) ** 0.63;

function makeForm(index: number) {
  const { ribs, width, height, twist } = forms[index];
  const path = new Spine(index);
  const count = ribs * profile.length;
  const frames = path.computeFrenetFrames(count, true);
  const positions = new Float32Array(count * steps * 3);
  const finish = new Float32Array(count * steps * 2);
  const faces = [];
  const p = new Vector3();
  const axis = new Vector3();
  const normal = new Vector3();
  const across = new Vector3();
  const samples = path.getSpacedPoints(80);

  for (let row = 0; row < count; row++) {
    const [offset, radius, value] = profile[row % profile.length];
    const rib = Math.floor(row / profile.length);
    const u = (rib + offset) / ribs;
    const angle = tau * u * twist + 0.34;
    path.getPointAt(u, axis);
    // Interpolate the parallel-transport frame at the actual bevel location.
    const frame = count * u;
    const left = Math.floor(frame);
    normal.lerpVectors(frames.normals[left], frames.normals[left + 1], frame - left).normalize();
    across.lerpVectors(frames.binormals[left], frames.binormals[left + 1], frame - left).normalize();
    for (let s = 0; s < steps; s++) {
      const turn = (s / steps) * tau;
      const x = width * radius * rounded(Math.cos(turn));
      const y = height * radius * rounded(Math.sin(turn));
      p.copy(axis)
        .addScaledVector(normal, x * Math.cos(angle) - y * Math.sin(angle))
        .addScaledVector(across, x * Math.sin(angle) + y * Math.cos(angle));
      let nearby = 100;
      for (let k = 0; k < 80; k++) {
        const delta = Math.abs(k / 80 - u);
        if (delta > 0.09 && delta < 0.91) nearby = Math.min(nearby, p.distanceToSquared(samples[k]));
      }
      const id = row * steps + s;
      p.toArray(positions, id * 3);
      finish[id * 2] = value * Math.min(1, Math.max(0.2, Math.sqrt(nearby) * 0.52 - 0.28));
      const band = (rib + Math.floor(ribs * 0.07)) % ribs;
      finish[id * 2 + 1] = band < 6 || band === 8 ? 1 : 0;
      const next = (row + 1) % count;
      const shift = next === 0 && twist === 1.5 ? steps / 2 : 0;
      const b = row * steps + ((s + 1) % steps);
      const c = next * steps + ((s + shift) % steps);
      const d = next * steps + ((s + shift + 1) % steps);
      faces.push(id, b, c, b, d, c);
    }
  }

  const model = new BufferGeometry();
  model.setAttribute("position", new Float32BufferAttribute(positions, 3));
  model.setAttribute("finish", new Float32BufferAttribute(finish, 2));
  model.setIndex(faces);
  model.computeVertexNormals();
  model.center();
  return model;
}

// Analytic studio lights keep the reflections tied to the camera. No HDRI,
// remote textures or post-processing passes are needed.
function studio() {
  return new ShaderMaterial({
    vertexShader: `
      attribute vec2 finish;
      varying vec2 vFinish;
      varying vec3 vN;
      varying vec3 vP;
      void main(){
        vFinish = finish;
        vN = normalMatrix * normal;
        vP = position;
        gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.);
      }
    `,
    fragmentShader: `
      varying vec2 vFinish;
      varying vec3 vN;
      varying vec3 vP;
      float strip(float x, float w, float blur) {
        return 1.0 - smoothstep(w, w + blur, abs(x));
      }
      void main() {
        vec3 n = normalize(vN);
        vec3 r = reflect(vec3(0.,0.,-1.), n);
        float key = strip(r.y + .36*r.x - .55, .11, .43);
        float edge = strip(r.x + .2*r.z + .76, .032, .12);
        float fill = strip(r.x - .32*r.y - .84, .056, .19);
        float bounce = strip(r.y + .8, .09, .3);
        float rim = pow(1.-abs(n.z), 3.);
        float gloss = strip(r.y + .36*r.x - .32, .02, .046);
        float light = .095 + .14*n.y + .62*key + .66*edge + .59*fill + .27*bounce + .2*rim + .33*gloss;
        float ao = vFinish.x;
        vec3 metal = mix(vec3(.04,.048,.052), vec3(.96,.98,1.), clamp(light,0.,1.));
        metal += vec3(.04,.027,0.) * bounce;
        vec3 lacquer = vec3(.81,1.,.12) * (.86 + .19*n.y + .16*key) + vec3(.33*gloss);
        vec3 color = mix(metal, lacquer, smoothstep(.3,.7,vFinish.y)) * ao;
        float grain = fract(sin(dot(floor(vP * 490.), vec3(12.9898,78.233,51.37)))*43758.545);
        gl_FragColor = vec4(color + (grain - .5) * .028, 1.);
      }
    `,
  });
}

export function createSculpture(canvas: HTMLCanvasElement, index: number) {
  const renderer = new WebGLRenderer({ canvas, antialias: true, alpha: true, powerPreference: "low-power" });
  const scene = new Scene();
  const camera = new OrthographicCamera(-4.5, 4.5, 4.5, -4.5, 0.1, 32);
  camera.position.z = 12;
  const mesh = new Mesh(makeForm(index), studio());
  scene.add(mesh);
  let active = index;

  return {
    select(next: number) {
      if (next === active) return;
      const model = makeForm(next);
      mesh.geometry.dispose();
      mesh.geometry = model;
      active = next;
    },
    resize(pixels: number) {
      renderer.setSize(pixels, pixels, false);
    },
    draw(seconds: number, x: number, y: number) {
      const [pitch, yaw, roll] = forms[active].pose;
      mesh.rotation.set(
        pitch + y * 0.23 + Math.sin(seconds * 0.55) * 0.16,
        yaw + x * 0.32 + Math.sin(seconds * 0.4) * 0.26,
        roll + Math.sin(seconds * 0.23) * 0.1,
      );
      mesh.position.y = Math.sin(seconds * 0.76) * 0.064;
      renderer.render(scene, camera);
    },
    dispose() {
      mesh.geometry.dispose();
      mesh.material.dispose();
      renderer.dispose();
    },
  };
}
