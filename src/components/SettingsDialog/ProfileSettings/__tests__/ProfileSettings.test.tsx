import {fireEvent, screen, waitFor} from "@testing-library/react";
import {Provider} from "react-redux";
import {renderWithContext} from "testUtils";
import getTestStore from "utils/test/getTestStore";
import {Auth} from "store/features/auth/types";
import {MENU_ENTRIES} from "constants/settings";
import {ProfileSettings} from "../ProfileSettings";

const USER_ID = "3f1c9a2e-7b4d-4e8a-9c1f-0a2b3c4d5e6f";

const renderProfile = (user: Auth) =>
  renderWithContext(
    <Provider store={getTestStore({auth: {user, initializationSucceeded: true}})}>
      <ProfileSettings />
    </Provider>,
    {context: MENU_ENTRIES.find((entry) => entry.key === "profile")!.value}
  );

// the id may be shown as text or in a read-only field
const queryUserId = () => screen.queryByText(USER_ID) ?? screen.queryByDisplayValue(USER_ID);

describe("ProfileSettings user id", () => {
  beforeEach(() => {
    Object.defineProperty(navigator, "clipboard", {
      value: {writeText: vi.fn().mockResolvedValue(undefined)},
      configurable: true,
    });
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it("shows the own user id to a signed in user together with a hint for administrators", () => {
    renderProfile({id: USER_ID, name: "Signed In", isAnonymous: false, instanceRole: "USER"});

    expect(queryUserId()).toBeInTheDocument();
    expect(screen.getByText(/scrumlr admin grant/)).toBeInTheDocument();
  });

  it("copies the user id to the clipboard", async () => {
    renderProfile({id: USER_ID, name: "Signed In", isAnonymous: false, instanceRole: "USER"});

    // fireEvent instead of userEvent: userEvent replaces navigator.clipboard with its own stub
    fireEvent.click(screen.getByRole("button", {name: /copy/i}));

    await waitFor(() => expect(navigator.clipboard.writeText).toHaveBeenCalledWith(USER_ID));
  });

  it("does not show a user id to anonymous users", () => {
    renderProfile({id: USER_ID, name: "Anonymous", isAnonymous: true});

    expect(queryUserId()).not.toBeInTheDocument();
    expect(screen.queryByText(/scrumlr admin grant/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", {name: /copy/i})).not.toBeInTheDocument();
  });
});
