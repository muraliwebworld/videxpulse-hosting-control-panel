import React from 'react';
import {
  Activity,
  ArrowUpCircle,
  Ban,
  BookOpen,
  Clock,
  Download,
  Flame,
  HardDrive,
  HardDriveUpload,
  LifeBuoy,
  Lock,
  MessageSquare,
  Palette,
  Power,
  RotateCw,
  ScanSearch,
  Server,
  ServerCog,
  Settings,
  ShieldCheck,
} from 'lucide-react';

interface HubItem {
  label: string;
  desc: string;
  href: string;
  tab?: string;
  external?: boolean;
  icon: React.ReactNode;
  badge?: string;
}

export function UtilitiesSettingsView({
  onNavigate,
  updateAvailable,
}: {
  onNavigate: (tab: string) => void;
  updateAvailable?: boolean;
}) {
  const groups: Array<{ title: string; subtitle: string; items: HubItem[] }> = [
    {
      title: 'Server settings',
      subtitle: 'Service health, resource monitoring, and host power controls',
      items: [
        {
          label: 'Server Status',
          desc: 'Start, stop, and restart Caddy, Nginx, Docker, and CrowdSec.',
          href: '/settings/status',
          tab: 'settings:status',
          icon: <Server className="w-4 h-4 text-indigo-400" />,
        },
        {
          label: 'System & Storage',
          desc: 'Memory breakdown, per-stack disk usage, and disk optimization.',
          href: '/settings/resources',
          tab: 'settings:resources',
          icon: <HardDrive className="w-4 h-4 text-sky-400" />,
        },
        {
          label: 'Restart Server',
          desc: 'Gracefully reboot the host VPS and all services.',
          href: '/settings/restart',
          tab: 'settings:restart',
          icon: <RotateCw className="w-4 h-4 text-amber-400" />,
        },
        {
          label: 'Stop Server',
          desc: 'Gracefully power off the host VPS operating system.',
          href: '/settings/stop',
          tab: 'settings:stop',
          icon: <Power className="w-4 h-4 text-rose-400" />,
        },
      ],
    },
    {
      title: 'Security',
      subtitle: 'Firewall rules, CrowdSec IPS, SSH hardening, and CVE scans',
      items: [
        {
          label: 'Firewall Rules',
          desc: 'Manage UFW / Firewalld TCP & UDP port rules.',
          href: '/settings/firewall',
          tab: 'settings:firewall',
          icon: <Flame className="w-4 h-4 text-orange-400" />,
        },
        {
          label: 'Banned IPs',
          desc: 'Inspect and unban IP addresses blocked by CrowdSec.',
          href: '/settings/banned',
          tab: 'settings:banned',
          icon: <Ban className="w-4 h-4 text-rose-400" />,
        },
        {
          label: 'Security Shield',
          desc: 'SSH posture audit and root password login hardening.',
          href: '/settings/shield',
          tab: 'settings:shield',
          icon: <ShieldCheck className="w-4 h-4 text-emerald-400" />,
        },
        {
          label: 'Vuln Scanner',
          desc: 'OS package update audit and Trivy container CVE scanner.',
          href: '/scanner',
          tab: 'scanner',
          icon: <ScanSearch className="w-4 h-4 text-indigo-400" />,
        },
      ],
    },
    {
      title: 'Utilities',
      subtitle: 'Web server tuning, SSL, cron schedules, webhooks, and upgrades',
      items: [
        {
          label: 'Web Server & PHP',
          desc: 'Global Nginx, Apache, and PHP-FPM upload & memory limits.',
          href: '/settings/webserver',
          tab: 'settings:webserver',
          icon: <ServerCog className="w-4 h-4 text-indigo-400" />,
        },
        {
          label: 'SSL Monitor',
          desc: 'Auto-SSL status and custom PEM certificate uploads.',
          href: '/ssl',
          tab: 'ssl',
          icon: <Lock className="w-4 h-4 text-emerald-400" />,
        },
        {
          label: 'Cron Jobs',
          desc: 'Manage scheduled tasks synced to /etc/cron.d/vxpanel-managed.',
          href: '/cron',
          tab: 'cron',
          icon: <Clock className="w-4 h-4 text-sky-400" />,
        },
        {
          label: 'Events & n8n',
          desc: 'Real-time event bus logs and signed n8n webhooks.',
          href: '/events',
          tab: 'events',
          icon: <Activity className="w-4 h-4 text-amber-400" />,
        },
        {
          label: 'Backups',
          desc: 'AES-256-GCM encrypted S3 backups and schedules.',
          href: '/backups',
          tab: 'backups',
          icon: <HardDriveUpload className="w-4 h-4 text-indigo-400" />,
        },
        {
          label: 'Self Upgrade Notification',
          desc: 'Check for new releases on videxpulse.com and upgrade.',
          href: '/settings/upgrade',
          tab: 'settings:upgrade',
          icon: <ArrowUpCircle className="w-4 h-4 text-amber-400" />,
          badge: updateAvailable ? 'NEW' : undefined,
        },
      ],
    },
    {
      title: 'Help and Support',
      subtitle: 'Community discussions, support tickets, docs, and setup guides',
      items: [
        {
          label: 'Forum',
          desc: 'Discuss features and workflows on the VidexPulse Community.',
          href: 'https://www.videxpulse.com/community',
          external: true,
          icon: <MessageSquare className="w-4 h-4 text-sky-400" />,
        },
        {
          label: 'Support',
          desc: 'Open a support ticket with the VidexPulse team.',
          href: 'https://www.videxpulse.com/support',
          external: true,
          icon: <LifeBuoy className="w-4 h-4 text-emerald-400" />,
        },
        {
          label: 'Documentation',
          desc: 'Read the complete menu-by-menu user guide.',
          href: 'https://www.videxpulse.com/products/control-panel/docs',
          external: true,
          icon: <BookOpen className="w-4 h-4 text-indigo-400" />,
        },
        {
          label: 'Installation instructions',
          desc: 'One-line installer, upgrade commands, and prerequisites.',
          href: 'https://www.videxpulse.com/products/control-panel',
          external: true,
          icon: <Download className="w-4 h-4 text-amber-400" />,
        },
      ],
    },
  ];

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <Settings className="w-5 h-5 text-indigo-400" />
            <span>Utilities &amp; Settings</span>
          </h2>
          <p className="text-xs text-slate-400">
            Quick access to server controls, security tools, utilities, branding, and VidexPulse support.
          </p>
        </div>

        <a
          href="/settings/brand"
          onClick={(e) => {
            if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
              e.preventDefault();
              onNavigate('settings:brand');
            }
          }}
          className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-medium text-white"
        >
          <Palette className="w-4 h-4" />
          <span>Custom Brand</span>
        </a>
      </div>

      {/* 4-Block Responsive Grid */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-5">
        {groups.map((grp) => (
          <div key={grp.title} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
            <div className="border-b border-slate-800 pb-3">
              <h3 className="text-sm font-semibold text-white">{grp.title}</h3>
              <p className="text-[11px] text-slate-400">{grp.subtitle}</p>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              {grp.items.map((item) => (
                <a
                  key={item.label}
                  href={item.href}
                  target={item.external ? '_blank' : undefined}
                  rel={item.external ? 'noopener noreferrer' : undefined}
                  onClick={(e) => {
                    if (!item.external && item.tab && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
                      e.preventDefault();
                      onNavigate(item.tab);
                    }
                  }}
                  className="flex items-start gap-2.5 p-3 rounded-lg bg-slate-950/70 border border-slate-800/80 hover:border-indigo-500/40 hover:bg-slate-800/40 transition text-left"
                >
                  <div className="mt-0.5 shrink-0">{item.icon}</div>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5 text-xs font-medium text-white">
                      <span className="truncate">{item.label}</span>
                      {item.badge && (
                        <span className="px-1.5 py-0.2 rounded bg-amber-500 text-slate-950 text-[9px] font-bold">
                          {item.badge}
                        </span>
                      )}
                    </div>
                    <p className="text-[11px] text-slate-400 mt-0.5 line-clamp-2">{item.desc}</p>
                  </div>
                </a>
              ))}
            </div>
          </div>
        ))}
      </div>

      {/* Custom Brand Card */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-start gap-3">
          <div className="p-2.5 rounded-lg bg-indigo-500/10 border border-indigo-500/30">
            <Palette className="w-5 h-5 text-indigo-400" />
          </div>
          <div>
            <h3 className="text-sm font-semibold text-white">Custom Brand</h3>
            <p className="text-xs text-slate-400">
              Upload a custom logo, favicon, panel title, and customize the login screen background color.
            </p>
          </div>
        </div>
        <a
          href="/settings/brand"
          onClick={(e) => {
            if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
              e.preventDefault();
              onNavigate('settings:brand');
            }
          }}
          className="px-4 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-medium text-white"
        >
          Configure Custom Brand →
        </a>
      </div>
    </div>
  );
}
