import {render, screen} from "@testing-library/react";
import {Provider} from "react-redux";
import {MemoryRouter, Route, Routes} from "react-router";
import {I18nextProvider} from "react-i18next";
import {Auth} from "store/features/auth/types";
import getTestStore from "utils/test/getTestStore";
import i18n from "i18nTest";
import {InstanceAdminGuard} from "../InstanceAdminGuard";

const renderGuard = (user: Auth | undefined) =>
  render(
    <I18nextProvider i18n={i18n}>
      <Provider store={getTestStore({auth: {user, initializationSucceeded: true}})}>
        <MemoryRouter initialEntries={["/admin"]}>
          <Routes>
            <Route
              path="/admin"
              element={
                <InstanceAdminGuard>
                  <h1>Administration content</h1>
                </InstanceAdminGuard>
              }
            />
            <Route path="/boards" element={<p>boards overview</p>} />
            <Route path="/" element={<p>homepage</p>} />
          </Routes>
        </MemoryRouter>
      </Provider>
    </I18nextProvider>
  );

const expectNotFoundPage = () => {
  expect(screen.getByText("Oh no! Error")).toBeInTheDocument();
  expect(screen.getByText("This page does not exist.")).toBeInTheDocument();
  expect(screen.queryByText("Administration content")).not.toBeInTheDocument();
  // the page must not reveal its existence by redirecting somewhere else
  expect(screen.queryByText("boards overview")).not.toBeInTheDocument();
  expect(screen.queryByText("homepage")).not.toBeInTheDocument();
};

describe("InstanceAdminGuard", () => {
  it("renders the protected content for a signed in instance administrator", () => {
    renderGuard({id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"});

    expect(screen.getByText("Administration content")).toBeInTheDocument();
    expect(screen.queryByText("Oh no! Error")).not.toBeInTheDocument();
  });

  it("shows the not-found page to a regular signed in user", () => {
    renderGuard({id: "user-id", name: "User", isAnonymous: false, instanceRole: "USER"});

    expectNotFoundPage();
  });

  it("shows the not-found page to a signed in user without a known instance role", () => {
    renderGuard({id: "user-id", name: "User", isAnonymous: false});

    expectNotFoundPage();
  });

  it("shows the not-found page to an anonymous user even if the role claims admin", () => {
    renderGuard({id: "anonymous-id", name: "Anonymous", isAnonymous: true, instanceRole: "ADMIN"});

    expectNotFoundPage();
  });

  it("shows the not-found page when nobody is signed in", () => {
    renderGuard(undefined);

    expectNotFoundPage();
  });
});
