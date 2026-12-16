import {
  BoxGeometry,
  DynamicDrawUsage,
  Euler,
  InstancedMesh,
  Matrix4,
  OrthographicCamera,
  Scene,
  ShaderMaterial,
  Vector3,
  WebGLRenderer,
} from "three";

export type Edition = "members" | "logs" | "notices" | "reports";

const { sin, cos, PI } = Math;
const TAU = 2 * PI;
const zAxis = new Vector3(0, 0, 1);

// Project individual foils in camera space. The orthographic drawing uses no
// WebGL context, so the artwork also works in software-rendered webviews.
function foil(kind: Edition, f: number, t: number) {
  const a = TAU * f;
  const radial = new Vector3(cos(a), sin(a), 0);
  const tangent = new Vector3(-sin(a), cos(a), 0);
  if (kind === "reports") {
    // A continuously twisting book block with a flat spine.
    const turn = (f - 0.5) * 1.85 + sin(f * PI + 0.48 * t) * 0.43;
    return {
      center: new Vector3(0.18 * sin(a + t * 0.35), 0, (f - 0.5) * 3.55),
      u: new Vector3(cos(turn), sin(turn), 0).multiplyScalar(1.84),
      v: new Vector3(-sin(turn), cos(turn), 0).multiplyScalar(1.32),
    };
  }
  if (kind === "logs") {
    const x = (f - 0.5) * 4.85;
    const height = 0.94 + 0.6 * cos(2 * a + 0.46 * t) + 0.3 * sin(3 * a - 0.6 * t);
    const tilt = 0.56 * sin(1.4 * a + t * 0.33);
    return {
      center: new Vector3(x, 0.45 * sin(a - t * 0.46), 0.25 * cos(a)),
      u: new Vector3(0, cos(tilt), sin(tilt)).multiplyScalar(1.05 + height * 0.38),
      v: new Vector3(0, -sin(tilt), cos(tilt)).multiplyScalar(0.95),
    };
  }
  if (kind === "notices") {
    const wave = cos(5 * a - 0.46 * t);
    return {
      center: radial
        .clone()
        .multiplyScalar(1.47 + 0.28 * wave)
        .setZ(0.42 * sin(5 * a - 0.46 * t)),
      u: radial
        .clone()
        .multiplyScalar(0.93 + 0.28 * wave)
        .addScaledVector(zAxis, 0.68 * sin(5 * a - 0.46 * t)),
      v: tangent.multiplyScalar(0.32).addScaledVector(zAxis, 0.73 + 0.24 * wave),
    };
  }
  // Half a turn around the ring reverses both sheet axes at the join.
  const spin = a * 1.5 + t * 0.22;
  const center = radial
    .clone()
    .multiplyScalar(1.73 + 0.16 * cos(3 * a + t * 0.36))
    .setZ(0.52 * sin(3 * a + t * 0.36));
  return {
    center,
    u: radial
      .clone()
      .multiplyScalar(1.11 * cos(spin))
      .addScaledVector(zAxis, 1.11 * sin(spin)),
    v: radial
      .multiplyScalar(-0.72 * sin(spin))
      .addScaledVector(zAxis, 0.72 * cos(spin))
      .addScaledVector(tangent, 0.07),
  };
}

const counts = { members: 102, notices: 106, reports: 54, logs: 58 };
function pose(kind: Edition, t: number, x: number, y: number) {
  const base = {
    reports: [1.04, -0.32, -0.32],
    logs: [0.45, -0.6, -0.27],
    notices: [0.73, -0.22, 0.36],
    members: [0.68, -0.36, -0.22],
  }[kind];
  return new Matrix4().makeRotationFromEuler(
    new Euler(
      base[0] + y * 0.65 + sin(0.34 * t) * 0.12,
      base[1] + x * 0.9 + 0.2 * sin(0.28 * t),
      base[2] + 0.12 * cos(0.2 * t),
    ),
  );
}

function drawEdition(ctx: CanvasRenderingContext2D, kind: Edition, t: number, x: number, y: number) {
  const { width: w, height: h } = ctx.canvas;
  const scale = Math.min(w, h) / (kind === "reports" ? 6.05 : 6.95);
  const transform = pose(kind, t, x, y);
  const count = counts[kind];
  const sheets = Array.from({ length: count }, (_, i) => {
    const { center, u, v } = foil(kind, i / count, t);
    center.applyMatrix4(transform);
    u.applyMatrix4(transform);
    v.applyMatrix4(transform);
    const normal = new Vector3().crossVectors(u, v).normalize();
    if (normal.z < 0) normal.negate();
    const pts = [
      [-1, -1],
      [1, -1],
      [1, 1],
      [-1, 1],
    ].map(([a, b]) => center.clone().addScaledVector(u, a).addScaledVector(v, b));
    return { center, pts, normal };
  }).sort((a, b) => a.center.z - b.center.z);
  ctx.clearRect(0, 0, w, h);
  ctx.save();
  ctx.translate(w * 0.5, h * 0.5);
  ctx.scale(scale, -scale);
  ctx.lineJoin = "round";
  ctx.lineWidth = Math.max(1 / scale, 0.007);
  for (const {
    pts: [a, b, c, d],
    normal: n,
    center,
  } of sheets) {
    const light = Math.max(0, Math.min(1, 0.38 + n.y * 0.31 - n.x * 0.23 + n.z * 0.25 + center.z * 0.075));
    const front = ctx.createLinearGradient(a.x, a.y, c.x, c.y);
    const ink = (strength: number) => `rgb(${Math.round(19 + 232 * strength)} ${Math.round(42 + 211 * strength)} 255)`;
    const dark = 0.09 + light * 0.52;
    front.addColorStop(0, ink(dark));
    front.addColorStop(0.41, ink(0.45 + 0.42 * light));
    front.addColorStop(0.87, ink(0.78 + 0.2 * light));
    front.addColorStop(1, ink(0.55 + 0.4 * light));
    ctx.fillStyle = front;
    ctx.beginPath();
    ctx.moveTo(a.x, a.y);
    ctx.lineTo(b.x, b.y);
    ctx.lineTo(c.x, c.y);
    ctx.lineTo(d.x, d.y);
    ctx.closePath();
    ctx.fill();
    ctx.strokeStyle = "rgba(18,28,146,.68)";
    ctx.stroke();
    ctx.strokeStyle = "rgba(255,255,255,.93)";
    ctx.beginPath();
    ctx.moveTo(b.x, b.y);
    ctx.lineTo(c.x, c.y);
    ctx.lineTo(d.x, d.y);
    ctx.stroke();
  }
  ctx.restore();
}
// Draw the entire sculpture with a single instanced mesh. Each plate has an
// actual bevel highlight and visible thickness, including the back faces.
export function mountStudy(canvas: HTMLCanvasElement, kind: Edition) {
  const context = canvas.getContext("webgl2", { alpha: true, antialias: true, powerPreference: "low-power" });
  if (!context) {
    const ctx = canvas.getContext("2d");
    return {
      resize(w: number, h: number) {
        canvas.width = w;
        canvas.height = h;
      },
      draw(t: number, x: number, y: number) {
        if (ctx) drawEdition(ctx, kind, t, x, y);
      },
      dispose() {
        ctx?.clearRect(0, 0, canvas.width, canvas.height);
      },
    };
  }
  const renderer = new WebGLRenderer({ canvas, context, alpha: true, antialias: true });
  const camera = new OrthographicCamera(-4, 4, 4, -4, 0.1, 30);
  camera.position.z = 12;
  const scene = new Scene();
  const count = counts[kind];
  const geometry = new BoxGeometry(2, 2, 2);
  const material = new ShaderMaterial({
    vertexShader: `
      varying vec3 vN;
      varying vec3 vP;
      varying vec3 vLocal;
      void main(){
        vLocal=position;
        vec4 p = instanceMatrix*vec4(position,1.);
        vP = p.xyz;
        vN = normalize(mat3(instanceMatrix)*normal);
        gl_Position=projectionMatrix*modelViewMatrix*p;
      }
    `,
    fragmentShader: `
      varying vec3 vN;
      varying vec3 vP;
      varying vec3 vLocal;
      void main(){
        vec3 n = normalize(vN);
        float lambert = .5+.5*dot(n,normalize(vec3(-.58, .92, .75)));
        vec3 r = reflect(vec3(0.,0.,-1.),n);
        float key = pow(max(0.,1. - abs(.3*r.x + r.y + .13*vP.y-.22)), 6.);
        float top = smoothstep(-1.,1.,.68*vLocal.y+.46*vLocal.x);
        float upper = smoothstep(-2.,2.,vP.y + .25*vP.z);
        vec2 edge = (vec2(1.)-abs(vLocal.xy)) / max(fwidth(vLocal.xy),vec2(.0001));
        float rim = 1.-smoothstep(.0,1.18,min(edge.x,edge.y));
        float sheen = .48*lambert + .16*upper + .16*top + .32*key + .045*vP.z;
        vec3 tint=mix(vec3(.05,.095,.24),vec3(.30,.53,.99),top*.8);
        vec3 color=mix(tint,vec3(.93,.976,1.),smoothstep(.19,.94,sheen));
        color+=.11*pow(1.-abs(n.z),2.);
        vec3 silver=mix(vec3(.27,.46,.95),vec3(.96,.985,1.),smoothstep(-.7,.5, .4*n.x + n.y + .18*vP.y));
        gl_FragColor=vec4(mix(color,silver,rim),1.);
      }
    `,
  });
  const mesh = new InstancedMesh(geometry, material, count);
  mesh.instanceMatrix.setUsage(DynamicDrawUsage);
  mesh.frustumCulled = false;
  scene.add(mesh);
  const basis = new Matrix4();
  const axis = new Vector3();
  return {
    resize(w: number, h: number) {
      renderer.setSize(w, h, false);
      const radius = (kind === "reports" ? 3.03 : 3.48) / Math.min(w, h);
      camera.left = -w * radius;
      camera.right = w * radius;
      camera.top = h * radius;
      camera.bottom = -h * radius;
      camera.updateProjectionMatrix();
    },
    draw(t: number, x: number, y: number) {
      const orientation = pose(kind, t, x, y);
      for (let i = 0; i < count; i++) {
        const { center, u, v } = foil(kind, i / count, t);
        axis.crossVectors(u, v).normalize().multiplyScalar(0.012);
        basis.makeBasis(u, v, axis).setPosition(center).premultiply(orientation);
        mesh.setMatrixAt(i, basis);
      }
      mesh.instanceMatrix.needsUpdate = true;
      renderer.render(scene, camera);
    },
    dispose() {
      mesh.dispose();
      geometry.dispose();
      material.dispose();
      renderer.dispose();
    },
  };
}
