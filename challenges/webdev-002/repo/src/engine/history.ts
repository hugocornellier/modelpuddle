/** A bounded undo/redo stack of reversible steps. */
export class History<Step> {
  private readonly done: Step[] = [];
  private readonly undone: Step[] = [];

  constructor(private readonly limit = 200) {}

  record(step: Step): void {
    this.done.push(step);
    if (this.done.length > this.limit) {
      this.done.shift();
    }
    this.undone.length = 0;
  }

  /** The step to reverse, which moves to the redo side. */
  takeUndo(): Step | undefined {
    const step = this.done.pop();
    if (step !== undefined) {
      this.undone.push(step);
    }
    return step;
  }

  /** The step to apply again, which moves back to the undo side. */
  takeRedo(): Step | undefined {
    const step = this.undone.pop();
    if (step !== undefined) {
      this.done.push(step);
    }
    return step;
  }

  get canUndo(): boolean {
    return this.done.length > 0;
  }

  get canRedo(): boolean {
    return this.undone.length > 0;
  }

  clear(): void {
    this.done.length = 0;
    this.undone.length = 0;
  }
}
