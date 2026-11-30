import { useEffect, useRef } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'

const NAV_LINKS = [
  { to: '/', label: 'Overview' },
  { to: '/transactions', label: 'Transactions' },
  { to: '/trends', label: 'Trends' },
] as const

export function Navbar() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const headerRef = useRef<HTMLElement>(null)
  const innerRef = useRef<HTMLDivElement>(null)
  const menuRef = useRef<HTMLUListElement>(null)

  useEffect(() => {
    const header = headerRef.current
    const inner = innerRef.current
    const menu = menuRef.current
    if (!header || !inner || !menu) return

    let lastWidth = inner.clientWidth

    const measure = (forceMeasure: boolean) => {
      const wasCollapsed = !header.classList.contains('is-wide')
      const currentWidth = inner.clientWidth
      if (!forceMeasure && wasCollapsed && currentWidth <= lastWidth) {
        lastWidth = currentWidth
        return
      }
      lastWidth = currentWidth

      let wasOpen = false
      try {
        wasOpen = menu.matches(':popover-open')
      } catch {
        wasOpen = false
      }

      header.classList.add('is-measuring')
      header.classList.add('is-wide')
      menu.removeAttribute('popover')

      const fits = inner.scrollWidth <= inner.clientWidth
      if (!fits) {
        header.classList.remove('is-wide')
        menu.setAttribute('popover', 'auto')
        if (wasOpen && typeof menu.showPopover === 'function') {
          try {
            menu.showPopover()
          } catch {
            // ignore if already open
          }
        }
      }

      requestAnimationFrame(() => {
        header.classList.remove('is-measuring')
      })
    }

    measure(true)

    const ro = new ResizeObserver(() => {
      const isWide = header.classList.contains('is-wide')
      measure(isWide)
    })
    ro.observe(header)
    ro.observe(menu)
    return () => ro.disconnect()
  }, [])

  const closeMenuIfPopover = () => {
    const menu = menuRef.current
    if (!menu) return
    if (menu.hasAttribute('popover') && typeof menu.hidePopover === 'function') {
      try {
        menu.hidePopover()
      } catch {
        // ignore if closed
      }
    }
  }

  return (
    <header ref={headerRef} className="site-header">
      <div ref={innerRef} className="header-inner">
        <Link className="site-logo" to="/">
          <span className="logo-badge" aria-hidden="true">
            ₹
          </span>
          <span>Ledger</span>
        </Link>

        <nav className="site-nav" aria-label="Primary">
          <button
            className="menu-button"
            type="button"
            popoverTarget="site-menu"
            popoverTargetAction="toggle"
            aria-controls="site-menu"
          >
            <span>Menu</span>
          </button>

          <ul
            ref={menuRef}
            id="site-menu"
            className="site-menu"
            {...({ popover: 'auto' } as Record<string, string>)}
          >
            {NAV_LINKS.map((item) => {
              const active = pathname === item.to
              return (
                <li key={item.to}>
                  <Link
                    to={item.to}
                    aria-current={active ? 'page' : undefined}
                    onClick={closeMenuIfPopover}
                  >
                    {item.label}
                  </Link>
                </li>
              )
            })}
          </ul>
        </nav>
      </div>
    </header>
  )
}
