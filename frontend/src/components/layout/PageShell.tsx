import type { ReactNode } from "react";

interface PageShellProps {
  header: ReactNode;
  children: ReactNode;
}

/** 单页Dashboard的顶层容器:sticky header + 居中滚动的主内容区(见App.css
 * 的 .app-shell/.app-main)。 */
export function PageShell({ header, children }: PageShellProps) {
  return (
    <div className="app-shell">
      {header}
      <main className="app-main">{children}</main>
    </div>
  );
}
