import {act, screen, waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {render} from "testUtils";
import {AdminLiveRegionProvider, useAdminAnnounce} from "../AdminLiveRegion";
import {AdminSettingRow, AdminSettingRowProps} from "../AdminSettingRow";

const liveRegions = () => Array.from(document.querySelectorAll('[aria-live="polite"]'));
const liveRegion = () => {
  const regions = liveRegions();
  expect(regions).toHaveLength(1);
  return regions[0];
};

// screen readers announce a live region when its content changes; records every change from now on
const watchChanges = (element: Element) => {
  const changes: MutationRecord[] = [];
  const observer = new MutationObserver((records) => changes.push(...records));
  observer.observe(element, {childList: true, subtree: true, characterData: true});
  return {changes, stop: () => observer.disconnect()};
};

let announce: (message: string) => void = () => {};

const Announcer = () => {
  announce = useAdminAnnounce();
  return null;
};

const MESSAGE = "Join boards: Couldn't save the change.";

describe("AdminLiveRegion", () => {
  it("announces a message in the live region", async () => {
    render(
      <AdminLiveRegionProvider>
        <Announcer />
      </AdminLiveRegionProvider>
    );

    act(() => announce(MESSAGE));

    await waitFor(() => expect(liveRegion()).toHaveTextContent(MESSAGE));
  });

  it("announces the same message again when it is repeated", async () => {
    render(
      <AdminLiveRegionProvider>
        <Announcer />
      </AdminLiveRegionProvider>
    );
    act(() => announce(MESSAGE));
    await waitFor(() => expect(liveRegion()).toHaveTextContent(MESSAGE));

    const watch = watchChanges(liveRegion());
    act(() => announce(MESSAGE));

    await waitFor(() => expect(watch.changes.length).toBeGreaterThan(0));
    await waitFor(() => expect(liveRegion()).toHaveTextContent(MESSAGE));
    watch.stop();
  });

  it("uses one live region for nested pages and sections", () => {
    render(
      <AdminLiveRegionProvider>
        <AdminLiveRegionProvider>
          <Announcer />
        </AdminLiveRegionProvider>
        <AdminLiveRegionProvider>
          <Announcer />
        </AdminLiveRegionProvider>
      </AdminLiveRegionProvider>
    );

    expect(liveRegions()).toHaveLength(1);
  });

  it("announces a failed retry with the same error again", async () => {
    const onToggle = vi.fn();
    const base: AdminSettingRowProps = {id: "join", label: "Join boards", checked: true, pending: false, onToggle};
    const view = render(
      <AdminLiveRegionProvider>
        <AdminSettingRow {...base} />
      </AdminLiveRegionProvider>
    );
    const update = (next: Partial<AdminSettingRowProps>) =>
      view.rerender(
        <AdminLiveRegionProvider>
          <AdminSettingRow {...base} {...next} />
        </AdminLiveRegionProvider>
      );
    update({pending: true});
    update({pending: false, error: "Couldn't save the change."});
    await waitFor(() => expect(liveRegion()).toHaveTextContent(/couldn.t save the change/i));

    await userEvent.click(screen.getByRole("button", {name: /try again/i}));
    const watch = watchChanges(liveRegion());
    update({pending: true, error: undefined});
    update({pending: false, error: "Couldn't save the change."});

    await waitFor(() => expect(watch.changes.length).toBeGreaterThan(0));
    await waitFor(() => expect(liveRegion()).toHaveTextContent(/couldn.t save the change/i));
    watch.stop();
  });
});
