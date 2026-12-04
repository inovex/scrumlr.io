import {Provider} from "react-redux";
import {screen} from "@testing-library/react";
import {render} from "testUtils";
import {Auth} from "store/features/auth/types";
import getTestStore from "utils/test/getTestStore";
import getTestParticipant from "utils/test/getTestParticipant";
import {SettingsDialog} from "components/SettingsDialog";
import {ENABLE_ALL} from "constants/settings";

const createSettingsDialog = (enableAll: boolean, isModerator: boolean) => (
  <Provider store={getTestStore({participants: {self: getTestParticipant({role: isModerator ? "MODERATOR" : "PARTICIPANT"}), others: [], focusInitiator: null}})}>
    <SettingsDialog enabledMenuItems={enableAll ? ENABLE_ALL : {appearance: true, feedback: true, profile: true}} />
  </Provider>
);

describe("SettingsDialog", () => {
  beforeEach(() => {
    const portal = global.document.createElement("div");
    portal.setAttribute("id", "portal");
    global.document.querySelector("body")!.appendChild(portal);
  });

  test("should render correctly", () => {
    const {container} = render(createSettingsDialog(true, true), {container: global.document.querySelector("#portal")!});
    expect(container).toMatchSnapshot();
  });

  it("should have all menu items", () => {
    const {container} = render(createSettingsDialog(true, true), {container: global.document.querySelector("#portal")!});
    const menuItems = container.getElementsByClassName("navigation__item");
    expect(menuItems.length).toBe(8);
  });

  it("should have limited menu items", () => {
    const {container} = render(createSettingsDialog(false, true), {container: global.document.querySelector("#portal")!});
    const menuItems = container.getElementsByClassName("navigation__item");
    expect(menuItems.length).toBe(4);
  });

  it("should have one menu item less available for non-moderators", () => {
    const {container} = render(createSettingsDialog(true, false), {container: global.document.querySelector("#portal")!});
    const menuItems = container.getElementsByClassName("navigation__item");
    expect(menuItems.length).toBe(7);
  });

  describe("administration entry", () => {
    const renderForUser = (user: Auth) =>
      render(
        <Provider store={getTestStore({auth: {user, initializationSucceeded: true}})}>
          <SettingsDialog enabledMenuItems={{appearance: true, feedback: true, profile: true}} />
        </Provider>,
        {container: global.document.querySelector("#portal")!}
      );

    it("links instance administrators to the administration page", () => {
      renderForUser({id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"});

      expect(screen.getByRole("link", {name: /administration/i})).toHaveAttribute("href", "/admin");
    });

    it("is hidden for regular users", () => {
      renderForUser({id: "user-id", name: "User", isAnonymous: false, instanceRole: "USER"});

      expect(screen.queryByRole("link", {name: /administration/i})).not.toBeInTheDocument();
    });

    it("is hidden for anonymous users even if the role claims admin", () => {
      renderForUser({id: "anonymous-id", name: "Anonymous", isAnonymous: true, instanceRole: "ADMIN"});

      expect(screen.queryByRole("link", {name: /administration/i})).not.toBeInTheDocument();
    });
  });
});
