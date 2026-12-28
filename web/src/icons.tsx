import type { ReactNode } from "react";

/** One stroked set on a 24px grid at 1.75px. The current page gets a heavier stroke. */
export type IconProps = { size?: number; strong?: boolean; filled?: boolean; className?: string };

function Svg({ size = 22, strong, filled, className, children }: IconProps & { children: ReactNode }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill={filled ? "currentColor" : "none"} stroke="currentColor"
      strokeWidth={strong ? 2.25 : 1.75} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className}>
      {children}
    </svg>
  );
}
const make = (d: ReactNode) => (p: IconProps) => <Svg {...p}>{d}</Svg>;

export const Home = make(<path d="M3.75 10.25 12 3.75l8.25 6.5v9.25a.75.75 0 0 1-.75.75H15v-6H9v6H4.5a.75.75 0 0 1-.75-.75z" />);
export const MapIcon = make(<><circle cx="5.5" cy="7" r="2" /><circle cx="17.5" cy="5.5" r="2" /><circle cx="12" cy="13.5" r="2" /><circle cx="18.5" cy="18.5" r="2" /><path d="m7.2 8.3 3.2 3.8M16.3 7.1l-3.2 4.8M13.7 14.7l3.2 2.6" /></>);
export const Search = make(<><circle cx="10.75" cy="10.75" r="6.5" /><path d="m20 20-4.4-4.4" /></>);
export const Plus = make(<path d="M12 5v14M5 12h14" />);
export const Talk = make(<path d="M20.25 11.6a8.25 8.25 0 0 1-12.1 7.3L3.75 20.25l1.4-4.15A8.25 8.25 0 1 1 20.25 11.6z" />);
export const User = make(<><circle cx="12" cy="8.5" r="3.75" /><path d="M4.75 20.25c.9-3.7 3.8-5.75 7.25-5.75s6.35 2.05 7.25 5.75" /></>);
export const Up = make(<path d="M12 4.5 4.75 12.25H9v7.25h6v-7.25h4.25z" />);
export const Down = make(<path d="M12 19.5 4.75 11.75H9V4.5h6v7.25h4.25z" />);
export const Bookmark = make(<path d="M6.5 4.75a1 1 0 0 1 1-1h9a1 1 0 0 1 1 1v15.5L12 16.5l-5.5 3.75z" />);
export const Clock = make(<><circle cx="12" cy="12" r="8.25" /><path d="M12 7.25V12l3.25 2" /></>);
export const Lock = make(<><rect x="5" y="10.75" width="14" height="9.5" rx="1" /><path d="M8 10.75V8a4 4 0 0 1 8 0v2.75" /></>);
export const Unlock = make(<><rect x="5" y="10.75" width="14" height="9.5" rx="1" /><path d="M8 10.75V8a4 4 0 0 1 7.6-1.7" /></>);
export const Note = make(<><path d="M9.5 17.75V5.5l9-1.75v12" /><circle cx="7" cy="17.75" r="2.5" /><circle cx="16" cy="15.75" r="2.5" /></>);
export const Play = make(<path d="M8 5.25v13.5L18.75 12z" />);
export const Pause = make(<path d="M9 6v12M15 6v12" />);
export const Next = make(<path d="M6 5.75v12.5L15.5 12zM18.5 5.75v12.5" />);
export const Close = make(<path d="M6.5 6.5l11 11M17.5 6.5l-11 11" />);
export const Left = make(<path d="m14.5 6-6 6 6 6" />);
export const Right = make(<path d="m9.5 6 6 6-6 6" />);
export const Menu = make(<path d="M4 7h16M4 12h16M4 17h16" />);
export const Sun = make(<><circle cx="12" cy="12" r="3.75" /><path d="M12 3v1.75M12 19.25V21M3 12h1.75M19.25 12H21M5.6 5.6l1.25 1.25M17.15 17.15l1.25 1.25M5.6 18.4l1.25-1.25M17.15 6.85l1.25-1.25" /></>);
export const Moon = make(<path d="M19.5 14.25A7.75 7.75 0 0 1 9.75 4.5a7.75 7.75 0 1 0 9.75 9.75z" />);
export const Out = make(<path d="M13.5 5H19v5.5M19 5l-8.5 8.5M10 6.5H5.75a.75.75 0 0 0-.75.75v11c0 .4.35.75.75.75h11c.4 0 .75-.35.75-.75V14" />);
export const Fit = make(<path d="M4.5 9V4.5H9M15 4.5h4.5V9M19.5 15v4.5H15M9 19.5H4.5V15" />);
export const Library = make(<path d="M5 4.5v15M9.5 4.5v15M13.6 5.4l4.9 14.2M4 19.5h7" />);
export const Upload = make(<path d="M12 15.5V4.5M7.5 8.75 12 4.25l4.5 4.5M4.5 15v4.25c0 .4.35.75.75.75h13.5c.4 0 .75-.35.75-.75V15" />);
export const File = make(<path d="M13.5 3.75H7a1 1 0 0 0-1 1v14.5a1 1 0 0 0 1 1h10a1 1 0 0 0 1-1V8.25zM13.5 3.75v4.5H18M9 12.5h6M9 16h4" />);
export const Folder = make(<path d="M3.75 6.5a.75.75 0 0 1 .75-.75h4.75l2 2.25h8.25c.4 0 .75.35.75.75v9.5a.75.75 0 0 1-.75.75h-15a.75.75 0 0 1-.75-.75z" />);
export const Film = make(<path d="M4 5.75h16v12.5H4zM8 5.75v12.5M16 5.75v12.5M4 10h4M4 14h4M16 10h4M16 14h4" />);
export const Pulse = make(<path d="M3.5 12h4l2.5-6.5 4 13 2.5-6.5h4" />);
export const Scroll = make(<><rect x="6.25" y="3.75" width="11.5" height="16.5" rx="1.25" /><path d="M10.4 9.1v5.8l4.4-2.9z" /></>);
export const Sound = make(<path d="M4.5 9.5v5h3.25l4.5 3.75V5.75L7.75 9.5zM15.5 9a4.25 4.25 0 0 1 0 6M18 6.5a7.75 7.75 0 0 1 0 11" />);
export const Hush = make(<path d="M4.5 9.5v5h3.25l4.5 3.75V5.75L7.75 9.5zM15.75 9.75l4.5 4.5M20.25 9.75l-4.5 4.5" />);
export const Stack = make(<><rect x="4" y="9.5" width="16" height="10.5" rx="1" /><path d="M6.25 6.75h11.5M8.5 4h7" /></>);
export const Chevron = make(<path d="m6.5 9.5 5.5 5.5 5.5-5.5" />);
export const Aim = make(<><circle cx="12" cy="12" r="8.25" /><circle cx="12" cy="12" r="3.5" /></>);
export const List = make(<path d="M4 6.5h11M4 11.5h11M4 16.5h7M18 13v7M14.5 16.5h7" />);
export const Grip = make(<path d="M5 9h14M5 15h14" />);
export const Words = make(<path d="M3.500 5.500h17v13h-17zM10 10.700a1.900 1.900 0 1 0 0 2.600M17 10.700a1.900 1.900 0 1 0 0 2.600" />);
export const Fill = make(<path d="M4.500 9.500v-5h5M19.500 14.500v5h-5M4.500 14.500v5h5M19.500 9.500v-5h-5" />);
export const Unfill = make(<path d="M9.500 4.500v5h-5M14.500 19.500v-5h5M9.500 19.500v-5h-5M14.500 4.500v5h5" />);
export const Globe = make(<><circle cx="12" cy="12" r="8.25" /><path d="M3.75 12h16.500M12 3.750c5 5 5 11.500 0 16.500M12 3.750c-5 5-5 11.500 0 16.500" /></>);
export const Check = make(<path d="m5 12.5 4.5 4.5L19 7.5" />);
export const Minus = make(<path d="M5 12h14" />);
export const More = ({ size = 22 }: IconProps) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><circle cx="5.5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="18.5" cy="12" r="1.6" /></svg>
);
