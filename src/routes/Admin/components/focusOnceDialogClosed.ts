/**
 * Moves the focus to an element after a dialog was closed.
 * Dialogs return the focus to where it was before they opened, deferred by a microtask once they are gone;
 * deferring the focus as well makes sure it ends up on the given element instead.
 *
 * @param target the element to focus, resolved when the focus is moved
 */
export const focusOnceDialogClosed = (target: () => HTMLElement | null | undefined) => {
  void Promise.resolve().then(() => target()?.focus());
};
