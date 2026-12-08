import fc from "fast-check";
import {Timer} from "utils/timer";

describe("Timer", () => {
  beforeAll(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2022, 0, 1, 13, 0, 0));
  });

  afterAll(() => {
    vi.useRealTimers();
  });

  describe("calculateTimeLeft", () => {
    it("should return the correct time left", () => {
      const endTime = new Date(2022, 0, 1, 14, 5, 10);
      const timeLeft = Timer.calculateTimeLeft(endTime);
      expect(timeLeft).toEqual({h: 1, m: 5, s: 10});
    });
  });

  describe("calculateElapsedTimePercentage", () => {
    it("should return the correct elapsed time percentage", () => {
      const startTime = new Date(2022, 0, 1, 10, 0, 0);
      const endTime = new Date(2022, 0, 1, 14, 0, 0);
      const elapsedTimePercentage = Timer.calculateElapsedTimePercentage(startTime, endTime);
      expect(elapsedTimePercentage).toBe(0.25);
    });
  });

  describe("addOffsetToDate", () => {
    it("should add the offset to the date", () => {
      const date = new Date(2020, 0, 1, 12, 0, 0);
      const offset = 3600000; // 1 hour in milliseconds
      const newDate = Timer.addOffsetToDate(date, offset);
      expect(newDate).toEqual(new Date(2020, 0, 1, 13, 0, 0));
    });

    it("should return undefined if the input date is undefined", () => {
      const newDate = Timer.addOffsetToDate(undefined, 0);
      expect(newDate).toBeUndefined();
    });
  });

  describe("removeOffsetFromDate", () => {
    it("should remove the offset from the date", () => {
      const date = new Date(2020, 0, 1, 12, 0, 0);
      const offset = 3600000; // 1 hour in milliseconds
      const newDate = Timer.removeOffsetFromDate(date, offset);
      expect(newDate).toEqual(new Date(2020, 0, 1, 11, 0, 0));
    });

    it("should return undefined if the input date is undefined", () => {
      const newDate = Timer.removeOffsetFromDate(undefined, 0);
      expect(newDate).toBeUndefined();
    });
  });

  describe("formatTimeLeft", () => {
    it("shows minutes and seconds below one hour", () => {
      expect(Timer.formatTimeLeft({h: 0, m: 5, s: 7})).toBe("05:07");
      expect(Timer.formatTimeLeft({h: 0, m: 0, s: 0})).toBe("00:00");
    });

    it("includes hours from one hour on", () => {
      expect(Timer.formatTimeLeft({h: 1, m: 0, s: 30})).toBe("1:00:30");
      expect(Timer.formatTimeLeft({h: 2, m: 15, s: 9})).toBe("2:15:09");
    });

    it("round-trips any remaining duration", () => {
      fc.assert(
        fc.property(fc.integer({min: 0, max: 23}), fc.integer({min: 0, max: 59}), fc.integer({min: 0, max: 59}), (h, m, s) => {
          const parts = Timer.formatTimeLeft({h, m, s}).split(":").map(Number);
          const [ph, pm, ps] = parts.length === 3 ? parts : [0, ...parts];
          expect(parts.length).toBe(h > 0 ? 3 : 2);
          expect(ph * 3600 + pm * 60 + ps).toBe(h * 3600 + m * 60 + s);
        })
      );
    });
  });

  describe("isTimeUp", () => {
    it("is false while only seconds are left", () => {
      expect(Timer.isTimeUp({h: 0, m: 0, s: 1})).toBe(false);
      expect(Timer.isTimeUp({h: 0, m: 0, s: 0})).toBe(true);
    });

    it("is true only when no hours, minutes and seconds are left", () => {
      fc.assert(
        fc.property(fc.integer({min: 0, max: 23}), fc.integer({min: 0, max: 59}), fc.integer({min: 0, max: 59}), (h, m, s) => {
          expect(Timer.isTimeUp({h, m, s})).toBe(h === 0 && m === 0 && s === 0);
        })
      );
    });
  });
});
