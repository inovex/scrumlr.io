import {screen, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Provider} from "react-redux";
import {render} from "testUtils";
import getTestApplicationState from "utils/test/getTestApplicationState";
import getTestStore from "utils/test/getTestStore";
import {AccessPolicy} from "store/features";
import {AccessSettings} from "../AccessSettings";

const OPTION_LABELS: Record<AccessPolicy, string> = {
  PUBLIC: "Open",
  BY_INVITE: "Approval",
  BY_PASSPHRASE: "Password Protected",
};

const renderAccessSettings = (allowedAccessPolicies: AccessPolicy[], defaultPolicy: AccessPolicy) => {
  const onSelectSessionPolicy = vi.fn();
  const baseView = getTestApplicationState().view;
  const store = getTestStore({
    view: {...baseView, allowedAccessPolicies, boardDefaults: {...baseView.boardDefaults, accessPolicy: defaultPolicy}},
  });
  render(
    <Provider store={store}>
      <AccessSettings onCancel={vi.fn()} onSelectSessionPolicy={onSelectSessionPolicy} cancelLabel="Go back" confirmLabel="Start Session" />
    </Provider>
  );
  return onSelectSessionPolicy;
};

// each option is a button named by its label followed by its description
const option = (policy: AccessPolicy) => screen.queryByRole("button", {name: new RegExp(`^${OPTION_LABELS[policy]}`)});
const isSelected = (policy: AccessPolicy) => (within(option(policy)!).getByRole("radio") as HTMLInputElement).checked;
const startButton = () => screen.getByRole("button", {name: "Start Session"});

describe("AccessSettings when creating a board", () => {
  it("offers all access policies when all are allowed", () => {
    renderAccessSettings(["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"], "PUBLIC");

    expect(option("PUBLIC")).toBeInTheDocument();
    expect(option("BY_INVITE")).toBeInTheDocument();
    expect(option("BY_PASSPHRASE")).toBeInTheDocument();
  });

  it("offers only the access policies allowed on this instance", () => {
    renderAccessSettings(["PUBLIC", "BY_INVITE"], "PUBLIC");

    expect(option("PUBLIC")).toBeInTheDocument();
    expect(option("BY_INVITE")).toBeInTheDocument();
    expect(option("BY_PASSPHRASE")).not.toBeInTheDocument();
  });

  it("preselects the default access policy of the instance and starts with it", async () => {
    const onSelectSessionPolicy = renderAccessSettings(["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"], "BY_INVITE");

    expect(isSelected("BY_INVITE")).toBe(true);
    expect(isSelected("PUBLIC")).toBe(false);

    await userEvent.click(startButton());

    expect(onSelectSessionPolicy).toHaveBeenCalledWith({policy: "BY_INVITE"});
  });

  it("starts with the policy of the clicked option, also when options before it are hidden", async () => {
    // BY_INVITE is hidden, so the second visible option is password protection
    const onSelectSessionPolicy = renderAccessSettings(["PUBLIC", "BY_PASSPHRASE"], "PUBLIC");

    await userEvent.click(option("BY_PASSPHRASE")!);
    await userEvent.type(screen.getByPlaceholderText("Enter password here"), "secret-pass");
    await userEvent.click(startButton());

    expect(onSelectSessionPolicy).toHaveBeenCalledWith({policy: "BY_PASSPHRASE", passphrase: "secret-pass"});
  });

  it("selects the only allowed policy", async () => {
    const onSelectSessionPolicy = renderAccessSettings(["BY_INVITE"], "BY_INVITE");

    expect(option("PUBLIC")).not.toBeInTheDocument();
    expect(option("BY_PASSPHRASE")).not.toBeInTheDocument();
    expect(isSelected("BY_INVITE")).toBe(true);

    await userEvent.click(startButton());

    expect(onSelectSessionPolicy).toHaveBeenCalledWith({policy: "BY_INVITE"});
  });

  it("shows the password field right away and requires a password when password protection is the default", async () => {
    const onSelectSessionPolicy = renderAccessSettings(["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"], "BY_PASSPHRASE");

    expect(isSelected("BY_PASSPHRASE")).toBe(true);
    expect(screen.getByPlaceholderText("Enter password here")).toBeInTheDocument();
    expect(startButton()).toBeDisabled();

    await userEvent.click(startButton());
    expect(onSelectSessionPolicy).not.toHaveBeenCalled();

    await userEvent.type(screen.getByPlaceholderText("Enter password here"), "secret-pass");
    await userEvent.click(startButton());

    expect(onSelectSessionPolicy).toHaveBeenCalledWith({policy: "BY_PASSPHRASE", passphrase: "secret-pass"});
  });
});
