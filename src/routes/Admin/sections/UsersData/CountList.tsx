import {Fragment} from "react";
import classNames from "classnames";

/** Numbers of data, e.g. "212 notes", as one list; separated by spaces, so they are read as separate items. */
export const CountList = ({items, plain = false}: {items: string[]; plain?: boolean}) => (
  <ul className={classNames("admin-users__counts", {"admin-users__counts--plain": plain})}>
    {items.map((item, index) => (
      <Fragment key={item}>
        {index > 0 && " "}
        <li>{item}</li>
      </Fragment>
    ))}
  </ul>
);
