import {screen} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {render} from "testUtils";
import {AdminLiveRegionProvider} from "../AdminLiveRegion";
import {AdminSettingRow, AdminSettingRowProps} from "../AdminSettingRow";

const LABEL = "Join boards";
const DESCRIPTION = "Sessions already running are not affected.";
const SAVE_ERROR = "Couldn't save the change.";
const LOCKED_REASON = "These settings only apply while anonymous sign-in is allowed.";

const SAVING = /^saving\s?…$/i;
const SAVED = /^saved$/i;

const renderRow = (props: Partial<AdminSettingRowProps> = {}) => {
  const onToggle = vi.fn();
  const base: AdminSettingRowProps = {id: "join", label: LABEL, description: DESCRIPTION, checked: true, pending: false, onToggle, ...props};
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
  return {onToggle, update};
};

const settingSwitch = () => screen.getByRole("switch", {name: LABEL});

// the page announces save results in one polite live region
const liveRegions = () => Array.from(document.querySelectorAll('[aria-live="polite"]'));
const liveRegion = () => {
  const regions = liveRegions();
  expect(regions).toHaveLength(1);
  return regions[0];
};

describe("AdminSettingRow", () => {
  it("shows the label as name and the description as description of the switch with the confirmed value", () => {
    renderRow();

    expect(settingSwitch()).toHaveAttribute("aria-checked", "true");
    expect(settingSwitch()).toHaveAccessibleDescription(DESCRIPTION);
    expect(screen.getByText(DESCRIPTION)).toBeInTheDocument();
  });

  it("requests the inverted value when the switch is clicked", async () => {
    const {onToggle} = renderRow({checked: false});

    await userEvent.click(settingSwitch());

    expect(onToggle).toHaveBeenCalledTimes(1);
    expect(onToggle).toHaveBeenCalledWith(true);
  });

  it("shows no save status and announces nothing before anything was saved", () => {
    renderRow();

    expect(screen.queryByText(SAVING)).not.toBeInTheDocument();
    expect(screen.queryByText(SAVED)).not.toBeInTheDocument();
    expect(liveRegion()).toHaveTextContent("");
  });

  it("shows 'Saving…' and keeps the confirmed value while the change is being saved", () => {
    const {update} = renderRow();

    update({pending: true});

    expect(screen.getByText(SAVING)).toBeInTheDocument();
    expect(settingSwitch()).toHaveAttribute("aria-checked", "true");
    expect(settingSwitch()).toHaveAttribute("aria-busy", "true");
  });

  it("ignores clicks while the change is being saved", async () => {
    const {onToggle, update} = renderRow();
    update({pending: true});

    await userEvent.click(settingSwitch());

    expect(onToggle).not.toHaveBeenCalled();
  });

  it("shows 'Saved' and announces the saved setting once saving succeeded", () => {
    const {update} = renderRow();
    update({pending: true});

    update({pending: false, checked: false});

    expect(screen.getByText(SAVED)).toBeInTheDocument();
    expect(screen.queryByText(SAVING)).not.toBeInTheDocument();
    expect(settingSwitch()).not.toHaveAttribute("aria-busy", "true");
    expect(liveRegion()).toHaveTextContent(/join boards/i);
    expect(liveRegion()).toHaveTextContent(/saved/i);
  });

  it("shows the error inline at the switch and announces it when saving failed", () => {
    const {update} = renderRow();
    update({pending: true});

    update({pending: false, error: SAVE_ERROR});

    expect(settingSwitch()).toHaveAccessibleDescription(new RegExp(SAVE_ERROR));
    expect(settingSwitch()).toHaveAttribute("aria-checked", "true");
    expect(screen.queryByText(SAVED)).not.toBeInTheDocument();
    expect(screen.queryByText(SAVING)).not.toBeInTheDocument();
    expect(liveRegion()).toHaveTextContent(/join boards/i);
    expect(liveRegion()).toHaveTextContent(/couldn.t save the change/i);
  });

  it("repeats the failed change when 'Try again' is clicked", async () => {
    const {onToggle, update} = renderRow({checked: true});
    await userEvent.click(settingSwitch());
    update({pending: true});
    update({pending: false, error: SAVE_ERROR});

    await userEvent.click(screen.getByRole("button", {name: /try again/i}));

    expect(onToggle).toHaveBeenCalledTimes(2);
    expect(onToggle).toHaveBeenNthCalledWith(1, false);
    expect(onToggle).toHaveBeenNthCalledWith(2, false);
  });

  it("offers no retry while there is no error", () => {
    renderRow();

    expect(screen.queryByRole("button", {name: /try again/i})).not.toBeInTheDocument();
  });

  describe("locked", () => {
    it("keeps the switch focusable, marks it as unavailable and keeps its value", async () => {
      renderRow({checked: true, lockedReason: LOCKED_REASON});

      await userEvent.tab();

      expect(settingSwitch()).toHaveFocus();
      expect(settingSwitch()).toHaveAttribute("aria-disabled", "true");
      expect(settingSwitch()).not.toBeDisabled();
      expect(settingSwitch()).toHaveAttribute("aria-checked", "true");
    });

    it("shows the reason visibly and as description of the switch", () => {
      renderRow({lockedReason: LOCKED_REASON});

      expect(screen.getByText(LOCKED_REASON)).toBeInTheDocument();
      expect(settingSwitch()).toHaveAccessibleDescription(new RegExp(LOCKED_REASON));
    });

    it("ignores clicks and key presses", async () => {
      const {onToggle} = renderRow({lockedReason: LOCKED_REASON});

      await userEvent.click(settingSwitch());
      settingSwitch().focus();
      await userEvent.keyboard("[Space]");
      await userEvent.keyboard("[Enter]");

      expect(onToggle).not.toHaveBeenCalled();
    });

    it("is not marked as unavailable without a reason", () => {
      renderRow();

      expect(settingSwitch()).not.toHaveAttribute("aria-disabled", "true");
    });
  });

  it("uses one live region for all rows of a page", () => {
    render(
      <AdminLiveRegionProvider>
        <AdminSettingRow id="create" label="Create boards" checked pending={false} onToggle={vi.fn()} />
        <AdminSettingRow id="join" label={LABEL} checked pending={false} onToggle={vi.fn()} />
      </AdminLiveRegionProvider>
    );

    expect(liveRegions()).toHaveLength(1);
  });
});
