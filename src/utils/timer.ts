export type TimeLeft = {h: number; m: number; s: number};

const calculateTimeLeft = (endTime: Date): TimeLeft => {
  const difference = +endTime - +Date.now();
  return {
    h: Math.max(Math.floor((difference / 1000 / 60 / 60) % 24), 0),
    m: Math.max(Math.floor((difference / 1000 / 60) % 60), 0),
    s: Math.max(Math.floor((difference / 1000) % 60), 0),
  };
};

const pad = (value: number) => String(value).padStart(2, "0");

// "mm:ss" below one hour, "h:mm:ss" from one hour on
const formatTimeLeft = ({h, m, s}: TimeLeft): string => (h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`);

const isTimeUp = ({h, m, s}: TimeLeft): boolean => h === 0 && m === 0 && s === 0;

// Returns the percentage of the total time that is left
const calculateElapsedTimePercentage = (startTime: Date, endTime: Date): number => {
  const difference = +Date.now() - +startTime;
  const total = +endTime - +startTime;
  return 1 - Math.min(difference / total, 1);
};

const addOffsetToDate = (date: Date | undefined, offset: number): Date | undefined => {
  if (!date) return undefined;
  return new Date(new Date(date).getTime() + offset);
};

const removeOffsetFromDate = (date: Date | undefined, offset: number): Date | undefined => {
  if (!date) return undefined;
  return new Date(new Date(date).getTime() - offset);
};

export const Timer = {
  calculateTimeLeft,
  formatTimeLeft,
  isTimeUp,
  calculateElapsedTimePercentage,
  addOffsetToDate,
  removeOffsetFromDate,
};
