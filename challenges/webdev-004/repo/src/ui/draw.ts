import type { Body } from "../dynamics/body";

export interface Camera {
  /** World x shown at the canvas's left edge. */
  left: number;
  /** World y shown at the canvas's bottom edge. */
  bottom: number;
  zoom: number;
}

const FILLS: Record<string, string> = {
  player: "#2f81f7",
  crate: "#bf8700",
  goal: "#1a7f37",
  hazard: "#cf222e",
};

/** Draws every body, flipping y so that up in the world is up on screen. */
export function drawWorld(context: CanvasRenderingContext2D, bodies: readonly Body[], camera: Camera): void {
  const { width, height } = context.canvas;
  context.clearRect(0, 0, width, height);
  context.save();
  context.translate(0, height);
  context.scale(camera.zoom, -camera.zoom);
  context.translate(-camera.left, -camera.bottom);
  context.lineWidth = 1 / camera.zoom;
  for (const body of bodies) {
    const points = body.worldPoints();
    context.beginPath();
    points.forEach((point, index) => {
      if (index === 0) {
        context.moveTo(point.x, point.y);
      } else {
        context.lineTo(point.x, point.y);
      }
    });
    context.closePath();
    context.globalAlpha = body.isSensor ? 0.4 : 1;
    context.fillStyle = FILLS[body.tag] ?? "#8c959f";
    context.fill();
    context.globalAlpha = 1;
    context.strokeStyle = "#24292f";
    context.stroke();
  }
  context.restore();
}

/** Keeps the followed body inside the middle third of the view. */
export function follow(camera: Camera, body: Body, viewWidth: number, viewHeight: number): Camera {
  const visibleWidth = viewWidth / camera.zoom;
  const visibleHeight = viewHeight / camera.zoom;
  let { left, bottom } = camera;
  const x = body.position.x;
  const y = body.position.y;
  if (x < left + visibleWidth / 3) {
    left = x - visibleWidth / 3;
  } else if (x > left + (visibleWidth * 2) / 3) {
    left = x - (visibleWidth * 2) / 3;
  }
  if (y < bottom + visibleHeight / 3) {
    bottom = y - visibleHeight / 3;
  } else if (y > bottom + (visibleHeight * 2) / 3) {
    bottom = y - (visibleHeight * 2) / 3;
  }
  return { ...camera, left, bottom };
}
