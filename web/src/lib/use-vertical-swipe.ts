import {
  type PointerEvent as ReactPointerEvent,
  useRef,
  useState,
} from "react";

const downThreshold = 80;
const upThreshold = 40;

type SwipeHandlers = {
  onSwipeUp?: () => void;
  onSwipeDown?: () => void;
};

// useVerticalSwipe reports a vertical flick when it is longer than the
// horizontal travel. Down needs 80px; up needs 40px. offset follows the finger.
export function useVerticalSwipe({ onSwipeUp, onSwipeDown }: SwipeHandlers) {
  const start = useRef<{ x: number; y: number; id: number } | null>(null);
  const actions = useRef<SwipeHandlers>({ onSwipeUp, onSwipeDown });
  actions.current = { onSwipeUp, onSwipeDown };
  const [offset, setOffset] = useState(0);

  function reset() {
    start.current = null;
    setOffset(0);
  }

  return {
    offset,
    onPointerDown(event: ReactPointerEvent) {
      if (event.pointerType === "mouse" && event.button !== 0) return;
      start.current = {
        x: event.clientX,
        y: event.clientY,
        id: event.pointerId,
      };
      const node = event.currentTarget;
      if (
        node instanceof Element &&
        typeof node.setPointerCapture === "function"
      ) {
        try {
          node.setPointerCapture(event.pointerId);
        } catch {
          // jsdom throws when the pointer is not active.
        }
      }
    },
    onPointerMove(event: ReactPointerEvent) {
      const origin = start.current;
      if (!origin || origin.id !== event.pointerId) return;
      setOffset(event.clientY - origin.y);
    },
    onPointerUp(event: ReactPointerEvent) {
      const origin = start.current;
      reset();
      if (!origin || origin.id !== event.pointerId) return;
      const dx = event.clientX - origin.x;
      const dy = event.clientY - origin.y;
      if (Math.abs(dy) <= Math.abs(dx)) return;
      if (dy > downThreshold) actions.current.onSwipeDown?.();
      else if (dy < -upThreshold) actions.current.onSwipeUp?.();
    },
    onPointerCancel() {
      reset();
    },
  };
}
