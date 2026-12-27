import { useEffect, useRef, useState } from "react";

import { Playtest, type PlayerInput } from "./editor/playtest";
import { SAMPLE_LEVEL } from "./sample";
import { drawWorld, follow, type Camera } from "./ui/draw";

const KEYS: Record<string, keyof PlayerInput> = {
  ArrowLeft: "left",
  KeyA: "left",
  ArrowRight: "right",
  KeyD: "right",
  ArrowUp: "jump",
  KeyW: "jump",
  Space: "jump",
};

export default function App() {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const playtestRef = useRef<Playtest | null>(null);
  const [status, setStatus] = useState("playing");

  useEffect(() => {
    const playtest = new Playtest(SAMPLE_LEVEL);
    playtestRef.current = playtest;
    const input: PlayerInput = { left: false, right: false, jump: false };
    let camera: Camera = { left: -40, bottom: -60, zoom: 2 };
    let frameRequest = 0;
    let last = performance.now();

    const onKey = (event: KeyboardEvent) => {
      const key = KEYS[event.code];
      if (key !== undefined) {
        input[key] = event.type === "keydown";
        event.preventDefault();
      }
    };
    const tick = (now: number) => {
      playtest.advance((now - last) / 1000, input);
      last = now;
      const canvas = canvasRef.current;
      const context = canvas?.getContext("2d");
      if (canvas && context) {
        camera = follow(camera, playtest.player, canvas.width, canvas.height);
        drawWorld(context, playtest.level.world.bodies, camera);
      }
      setStatus(playtest.state);
      frameRequest = requestAnimationFrame(tick);
    };

    window.addEventListener("keydown", onKey);
    window.addEventListener("keyup", onKey);
    frameRequest = requestAnimationFrame(tick);
    return () => {
      cancelAnimationFrame(frameRequest);
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("keyup", onKey);
      playtest.dispose();
    };
  }, []);

  return (
    <div className="app">
      <header className="app-header">
        <h1>Playtest: {SAMPLE_LEVEL.name}</h1>
        <span className={`status status-${status}`}>{status}</span>
        <button type="button" onClick={() => playtestRef.current?.restart()}>
          Restart
        </button>
      </header>
      <canvas ref={canvasRef} className="stage" width={960} height={540} />
      <footer className="app-footer">Arrows or WASD to move, Space to jump.</footer>
    </div>
  );
}
