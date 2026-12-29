import { LitElement, html, nothing } from "lit";
import { keyed } from "lit/directives/keyed.js";
import type { Wallpaper } from "./types";

// Renders the background. Live wallpapers pause whenever the shell tab is
// hidden, i.e. while a streaming app is in front, so they cost nothing then.

const VERT = `attribute vec2 p; void main(){ gl_Position = vec4(p, 0.0, 1.0); }`;

function fragment(user: string): string {
  return `precision mediump float;
uniform vec3 iResolution;
uniform float iTime;
${user}
void main(){ mainImage(gl_FragColor, gl_FragCoord.xy); }`;
}

/** Fraction of screen resolution shaders render at, to spare the Pi's GPU. */
const SHADER_SCALE = 0.5;
const SHADER_FPS = 30;

class ShaderRenderer {
  private gl: WebGLRenderingContext;
  private prog?: WebGLProgram;
  private raf = 0;
  private start = performance.now();
  private last = 0;
  private uRes?: WebGLUniformLocation | null;
  private uTime?: WebGLUniformLocation | null;

  constructor(private canvas: HTMLCanvasElement, source: string) {
    const gl = canvas.getContext("webgl", { antialias: false, alpha: false, powerPreference: "low-power" });
    if (!gl) throw new Error("WebGL unavailable");
    this.gl = gl;
    this.compile(source);
  }

  private compile(source: string) {
    const gl = this.gl;
    const sh = (type: number, src: string) => {
      const s = gl.createShader(type)!;
      gl.shaderSource(s, src);
      gl.compileShader(s);
      if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s) ?? "compile error");
      return s;
    };
    const prog = gl.createProgram()!;
    gl.attachShader(prog, sh(gl.VERTEX_SHADER, VERT));
    gl.attachShader(prog, sh(gl.FRAGMENT_SHADER, fragment(source)));
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(prog) ?? "link error");
    gl.useProgram(prog);
    const buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
    const loc = gl.getAttribLocation(prog, "p");
    gl.enableVertexAttribArray(loc);
    gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 0, 0);
    this.uRes = gl.getUniformLocation(prog, "iResolution");
    this.uTime = gl.getUniformLocation(prog, "iTime");
    this.prog = prog;
  }

  resize() {
    const w = Math.max(1, Math.floor(this.canvas.clientWidth * SHADER_SCALE));
    const h = Math.max(1, Math.floor(this.canvas.clientHeight * SHADER_SCALE));
    if (this.canvas.width !== w || this.canvas.height !== h) {
      this.canvas.width = w;
      this.canvas.height = h;
      this.gl.viewport(0, 0, w, h);
    }
  }

  private frame = (t: number) => {
    this.raf = requestAnimationFrame(this.frame);
    if (t - this.last < 1000 / SHADER_FPS) return;
    this.last = t;
    if (!this.prog) return;
    this.resize();
    const gl = this.gl;
    gl.uniform3f(this.uRes!, this.canvas.width, this.canvas.height, 1);
    gl.uniform1f(this.uTime!, (t - this.start) / 1000);
    gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
  };

  play() {
    if (!this.raf) this.raf = requestAnimationFrame(this.frame);
  }
  pause() {
    cancelAnimationFrame(this.raf);
    this.raf = 0;
  }
  destroy() {
    this.pause();
    this.gl.getExtension("WEBGL_lose_context")?.loseContext();
  }
}

export class TvWallpaper extends LitElement {
  wallpaper?: Wallpaper;
  private slide = 0;
  private slideTimer = 0;
  private shader?: ShaderRenderer;
  private renderedKey = "";

  protected createRenderRoot() {
    return this;
  }

  connectedCallback() {
    super.connectedCallback();
    document.addEventListener("visibilitychange", this.onVisibility);
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    document.removeEventListener("visibilitychange", this.onVisibility);
    this.teardown();
  }

  set(w: Wallpaper) {
    this.wallpaper = w;
    this.requestUpdate();
  }

  private onVisibility = () => {
    const hidden = document.hidden;
    this.querySelectorAll("video").forEach((v) => (hidden ? v.pause() : void v.play().catch(() => {})));
    if (hidden) this.shader?.pause();
    else this.shader?.play();
  };

  private teardown() {
    clearInterval(this.slideTimer);
    this.slideTimer = 0;
    this.shader?.destroy();
    this.shader = undefined;
  }

  protected render() {
    const w = this.wallpaper;
    if (!w) return nothing;
    const bg = w.color ?? "#000";
    const dim = w.dim ?? 0;
    let media: unknown = nothing;
    switch (w.kind) {
      case "image":
        media = html`<img class="wp-media" src=${w.sources?.[0] ?? ""} alt="" />`;
        break;
      case "slideshow": {
        const srcs = w.sources ?? [];
        media = srcs.map(
          (s, i) =>
            html`<img class="wp-media wp-slide ${i === this.slide % srcs.length ? "on" : ""}" src=${s} alt="" />`,
        );
        break;
      }
      case "video":
        media = html`<video class="wp-media" src=${w.sources?.[0] ?? ""} autoplay muted loop playsinline></video>`;
        break;
      case "shader":
        // A new canvas for each shader: the old one's WebGL context is
        // released on change and can't be used again (a lost context shows
        // as a grey box).
        media = keyed(w.shader ?? "", html`<canvas class="wp-media wp-shader"></canvas>`);
        break;
    }
    return html`<div class="wp" style="background:${bg}">
      ${media}
      <div class="wp-dim" style="opacity:${dim}"></div>
    </div>`;
  }

  protected updated() {
    const w = this.wallpaper;
    if (!w) return;
    const key = JSON.stringify(w);
    if (key === this.renderedKey) return;
    this.renderedKey = key;
    this.teardown();
    if (w.kind === "slideshow" && (w.sources?.length ?? 0) > 1) {
      this.slideTimer = window.setInterval(() => {
        this.slide++;
        this.requestUpdate();
      }, Math.max(5, w.intervalSeconds ?? 30) * 1000);
    }
    if (w.kind === "shader" && w.shader) {
      const canvas = this.querySelector<HTMLCanvasElement>("canvas.wp-shader");
      if (canvas) {
        try {
          this.shader = new ShaderRenderer(canvas, w.shader);
          if (!document.hidden) this.shader.play();
        } catch (e) {
          console.error("shader wallpaper failed", e);
        }
      }
    }
  }
}

customElements.define("tv-wallpaper", TvWallpaper);
