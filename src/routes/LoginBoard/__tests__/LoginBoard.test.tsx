import {screen} from "@testing-library/react";
import {Provider} from "react-redux";
import {render} from "testUtils";
import getTestStore from "utils/test/getTestStore";
import getTestApplicationState from "utils/test/getTestApplicationState";
import {LoginProvider} from "store/features/view/types";
import {LoginBoard} from "../LoginBoard";

const NO_LOGIN_AVAILABLE = /there isn't any valid login available/i;

type LoginOptions = {loginProviders: LoginProvider[]; anonymousLoginDisabled: boolean; enabledAuthProvider?: string[]};

// `enabledAuthProvider` is the legacy list of the server; `loginProviders` decides which providers are offered
const renderLoginBoard = ({loginProviders, anonymousLoginDisabled, enabledAuthProvider = []}: LoginOptions) =>
  render(
    <Provider store={getTestStore({view: {...getTestApplicationState().view, loginProviders, anonymousLoginDisabled, enabledAuthProvider}})}>
      <LoginBoard />
    </Provider>
  );

describe("LoginBoard", () => {
  it("shows the existing message when neither a provider nor anonymous sign-in is available", () => {
    renderLoginBoard({loginProviders: [], anonymousLoginDisabled: true});

    expect(screen.getByText(NO_LOGIN_AVAILABLE)).toBeInTheDocument();
    expect(screen.queryByRole("button", {name: /sign in with/i})).not.toBeInTheDocument();
  });

  it("offers a custom OpenID Connect provider that is only listed in the login providers", () => {
    renderLoginBoard({loginProviders: [{id: "acme-sso", type: "OIDC", displayName: "ACME SSO"}], anonymousLoginDisabled: true});

    expect(screen.getByRole("button", {name: /acme sso/i})).toBeInTheDocument();
    expect(screen.queryByText(NO_LOGIN_AVAILABLE)).not.toBeInTheDocument();
  });

  it("treats a provider that is missing in the login providers as not available", () => {
    renderLoginBoard({loginProviders: [], anonymousLoginDisabled: true, enabledAuthProvider: ["GOOGLE"]});

    expect(screen.getByText(NO_LOGIN_AVAILABLE)).toBeInTheDocument();
    expect(screen.queryByRole("button", {name: /sign in with google/i})).not.toBeInTheDocument();
  });

  it("offers the anonymous sign-in next to the providers when it is allowed", () => {
    renderLoginBoard({loginProviders: [{id: "google", type: "GOOGLE"}], anonymousLoginDisabled: false});

    expect(screen.getByRole("button", {name: /sign in with google/i})).toBeInTheDocument();
    expect(screen.getByRole("button", {name: /anonymous/i})).toBeInTheDocument();
  });
});
