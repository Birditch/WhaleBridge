// The guide (/guide): how whale is used, from installing it to taking it off again.
// Loaded by /guide alone. Every command here is in docs/cli.md, which test/guide.test.ts holds it to;
// what the words promise follows docs/guide.md.
//
// Text is written with `code`, **bold** and [links](/app), see src/lib/rich.ts. In a command,
// {install} and {login} stand for the two commands that name the hub the page is read from.
import type { Locale } from '@/lib/locale'

export type Block =
  | { kind: 'p'; text: string }
  /** A heading inside a section. */
  | { kind: 'h'; text: string }
  | { kind: 'cmd'; text: string; label?: string; config?: boolean }
  | { kind: 'list'; items: string[] }
  | { kind: 'table'; head: string[]; rows: string[][] }
  /** Things to do, each with the command that does it. */
  | { kind: 'cmds'; items: { what: string; command: string; note?: string }[] }
  | { kind: 'note'; tone?: 'warn'; title: string; text: string }
  /** Shown only where the hub has no domain for web services. */
  | { kind: 'noweb'; title: string; text: string }
  | { kind: 'tabs'; label: string; tabs: Tab[] }
  | { kind: 'links'; items: { label: string; href: string; note: string }[] }

export type TabId = 'script' | 'brew' | 'apt' | 'dnf' | 'windows'

export interface Tab {
  id: TabId
  label: string
  blocks: Block[]
}

export interface Section {
  id: string
  title: string
  /** What the table of contents calls it, where the title is too long for that. */
  short?: string
  lead?: string
  /** The last section is a list of where to read on, and is not a step. */
  plain?: boolean
  blocks: Block[]
}

export interface GuideMessages {
  docTitle: string
  navAria: string
  navHome: string
  navGuide: string
  eyebrow: string
  title: string
  lead: string
  tocLabel: string
  footerHome: string
  sections: Section[]
}

const APT = `sudo install -d -m 0755 /etc/apt/keyrings
sudo curl -fsSL -o /etc/apt/keyrings/whalebridge.asc https://whalebridge.dev/packages/whalebridge/whalebridge.asc
sudo curl -fsSL -o /etc/apt/sources.list.d/whalebridge.list https://whalebridge.dev/packages/whalebridge/whalebridge.list
sudo apt-get update && sudo apt-get install whalebridge`

const DNF = `sudo curl -fsSL -o /etc/pki/rpm-gpg/RPM-GPG-KEY-whalebridge https://whalebridge.dev/packages/whalebridge/whalebridge.asc
sudo curl -fsSL -o /etc/yum.repos.d/whalebridge.repo https://whalebridge.dev/packages/whalebridge/whalebridge.repo
sudo dnf install whalebridge`

const POWERSHELL = 'irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1 | iex'

const SCOOP = `scoop bucket add birditch https://github.com/Birditch/scoop-bucket
scoop install birditch/whalebridge`

const SSH_CONFIG = `Host mini
    User alice
    ProxyCommand whale connect mini/ssh --stdio`

const DOCS = 'https://github.com/Birditch/WhaleBridge/blob/main/docs/'

export const GUIDE_MESSAGES: Record<Locale, GuideMessages> = {
  zh: {
    docTitle: '使用方法 · 鲸桥 WhaleBridge',
    navAria: '页面导航',
    navHome: '首页',
    navGuide: '使用方法',
    eyebrow: '从安装到卸载',
    title: '使用方法',
    lead: '按顺序做一遍就能用起来。灰底的都是命令，点右边的按钮复制，粘贴到终端里运行。',
    tocLabel: '本页目录',
    footerHome: '首页',
    sections: [
      {
        id: 'install',
        title: '安装',
        lead: '每台要用鲸桥的电脑都装一次：提供服务的那台要装，要去连它的那台也要装。只用浏览器打开网页服务的人不用装。',
        blocks: [
          {
            kind: 'tabs',
            label: '安装方式',
            tabs: [
              {
                id: 'script',
                label: 'macOS · Linux',
                blocks: [
                  { kind: 'cmd', text: '{install}', label: '安装命令' },
                  {
                    kind: 'p',
                    text: '不需要管理员权限，程序装在 `~/.local/bin/whale`。装完新开一个终端，让 `whale` 命令生效。',
                  },
                ],
              },
              {
                id: 'brew',
                label: 'Homebrew',
                blocks: [
                  { kind: 'cmd', text: 'brew install birditch/tap/whalebridge', label: 'Homebrew 安装命令' },
                  {
                    kind: 'p',
                    text: 'macOS 和 Linux 都能用。以后更新也是运行 `whale update`，它会让 Homebrew 来更新，见下面的“更新”。',
                  },
                ],
              },
              {
                id: 'apt',
                label: 'Debian · Ubuntu',
                blocks: [
                  { kind: 'cmd', text: APT, label: 'APT 软件源的安装命令' },
                  {
                    kind: 'p',
                    text: '适合服务器：后台服务属于整台机器，开机就运行，不需要有人登录系统。装好之后，下一步的登录要写成 `sudo whale --system login`。以后随系统的更新一起更新。',
                  },
                ],
              },
              {
                id: 'dnf',
                label: 'Fedora · RHEL',
                blocks: [
                  { kind: 'cmd', text: DNF, label: 'YUM 软件源的安装命令' },
                  {
                    kind: 'p',
                    text: '适合服务器：后台服务属于整台机器，开机就运行，不需要有人登录系统。装好之后，下一步的登录要写成 `sudo whale --system login`。以后随系统的更新一起更新。',
                  },
                ],
              },
              {
                id: 'windows',
                label: 'Windows',
                blocks: [
                  { kind: 'cmd', text: POWERSHELL, label: 'PowerShell 安装命令' },
                  { kind: 'p', text: '在 PowerShell 里运行。也可以用 Scoop：' },
                  { kind: 'cmd', text: SCOOP, label: 'Scoop 安装命令' },
                  {
                    kind: 'note',
                    tone: 'warn',
                    title: 'Windows 版本是实验性的',
                    text: '在普通终端里登录之后没有自动的后台服务，要自己让 `whale daemon` 一直运行；也不会自动更新。',
                  },
                ],
              },
            ],
          },
          { kind: 'p', text: '装好之后看一眼版本，确认命令能用：' },
          { kind: 'cmd', text: 'whale version' },
        ],
      },
      {
        id: 'login',
        title: '登录',
        lead: '让这台电脑进入你的账号。同一个账号里的电脑才能互相连接。',
        blocks: [
          { kind: 'cmd', text: '{login}', label: '登录命令' },
          {
            kind: 'list',
            items: [
              '终端会打开浏览器，或者显示一个地址。用哪台设备打开这个地址都行。',
              '在页面上用 GitHub 登录，**核对页面上的验证码和终端里的一致**，再点批准。验证码 10 分钟内有效。',
              '批准以后，`whale` 自己装好后台服务并启动。以后你一登录系统它就在运行，不用再管。',
            ],
          },
          {
            kind: 'note',
            tone: 'warn',
            title: '只批准你自己刚刚发起的登录',
            text: '别人发来的链接和验证码一律拒绝：批准了，就是让对方的电脑进了你的账号。',
          },
          { kind: 'p', text: '给这台电脑起一个好记的短名字，后面的命令里要用到它：' },
          { kind: 'cmd', text: 'whale login --name mini' },
          {
            kind: 'p',
            text: '没有浏览器的服务器不用特别设置：照样运行，把终端里显示的地址拿到手机或另一台电脑上打开。',
          },
        ],
      },
      {
        id: 'expose',
        title: '接出服务',
        lead: '在**提供服务的那台电脑**上运行。你点名接出哪个，别人才能连哪个；没有接出的端口，谁也碰不到。',
        blocks: [
          {
            kind: 'cmds',
            items: [
              { what: 'SSH 登录', command: 'whale service add ssh', note: '先看这台电脑的 22 端口是不是 SSH。不是的话，告诉你看到了什么，并问你端口。' },
              { what: 'SSH 在别的端口上', command: 'whale service add ssh 2222', note: '写明了端口，就照写的接出。' },
              { what: '网页、开发服务器', command: 'whale service add web 3000', note: '得到一个 `https://` 地址，默认只有你自己登录后打得开。' },
              { what: '数据库、任意 TCP', command: 'whale service add tcp 5432 --name db', note: '数据库自己的密码照样留着。' },
              { what: '游戏服务器、任意 UDP', command: 'whale service add udp 27015 --name game', note: '只能给自己账号里的电脑用。' },
              { what: '局域网里的 NAS', command: 'whale service add nas 192.168.1.20:5000 --allow-lan', note: '目标是局域网里的另一台机器时，要加 `--allow-lan`。' },
              { what: '远程桌面', command: 'whale service add rdp', note: 'Windows 远程桌面，3389 端口。VNC 和 macOS 屏幕共享用 `vnc`。' },
              { what: 'Orca', command: 'whale service add orca', note: '完整的做法见[首页的 Orca 场景](/#scenarios)。' },
            ],
          },
          { kind: 'p', text: '全部模板和它们的默认值：' },
          { kind: 'cmd', text: 'whale service templates' },
          {
            kind: 'list',
            items: [
              '鲸桥只负责连过去，不负责启动那个程序。先让它在这台电脑上跑起来，再接出。',
              '服务的名字默认用模板名，同一台电脑上不能重名。同一种再接一个，用 `--name` 另起名字。',
              '还没有登录？`whale up web 3000` 一条命令做完登录和接出。',
            ],
          },
        ],
      },
      {
        id: 'modes',
        title: '谁能访问',
        lead: '每个服务有一种访问方式，决定谁能用它。模板已经选好了默认的，也可以改。',
        blocks: [
          {
            kind: 'table',
            head: ['访问方式', '谁能用', '对方怎么用', '适合'],
            rows: [
              ['`private` 私有', '你账号里的其他电脑', '那台电脑也装 `whale`、登录同一个账号，运行 `whale connect`', 'SSH、数据库、远程桌面、UDP'],
              ['`login` 登录后访问', '只有你自己', '在任何电脑或手机的浏览器里打开地址，用你的 GitHub 账号登录', '只给自己看的网页'],
              ['`link` 凭地址访问', '拿到地址的任何人。地址等同于密码', '把 `wss://` 地址填进支持 WebSocket 的应用', 'Orca 这类只能填地址的应用'],
              ['`public` 公开', '互联网上的任何人', '用浏览器直接打开地址', '本来就要给所有人看的网站'],
            ],
          },
          {
            kind: 'noweb',
            title: '这个门户还没有启用网页访问域名',
            text: '所以 `login` 和 `public` 现在用不了，`web` 模板会改为 `private` 接出，用 `whale connect` 访问。',
          },
          { kind: 'p', text: '改访问方式，只能在提供服务的那台电脑上做：' },
          {
            kind: 'cmd',
            text: 'whale service update web --mode public            # 公开，会先警告并要你确认\nwhale service update web --mode login             # 收回：只有你自己登录后打得开\nwhale service update db --allow laptop,office-mac # 私有服务只让这两台电脑连',
          },
          {
            kind: 'note',
            tone: 'warn',
            title: '公开之前想清楚',
            text: '`public` 没有任何门槛。不要公开管理界面、网页终端、数据库管理页和开发服务器：它们往往默认信任来访的人，被人打开就等于交出这台电脑。',
          },
        ],
      },
      {
        id: 'reach',
        title: '访问服务',
        lead: '网页直接用浏览器打开；其余的，从另一台装了 `whale` 的电脑上连。',
        blocks: [
          { kind: 'h', text: '网页：用浏览器打开' },
          {
            kind: 'p',
            text: '**谁能用**：`login` 只有你自己，`public` 是所有人。对方什么都不用装。在提供服务的电脑上看地址：',
          },
          { kind: 'cmd', text: 'whale service address web' },
          {
            kind: 'p',
            text: '它打印出一个 `https://` 地址，官方门户上形如 `https://web-ab12cd34.t.whalebridge.dev`，在浏览器里打开就行。`login` 的地址会先让你用 GitHub 登录，通过一次管 12 小时。',
          },
          { kind: 'h', text: '别的服务：在另一台电脑上开一个本机端口' },
          {
            kind: 'p',
            text: '**谁能用**：你账号里的其他电脑。在**要去连的那台电脑**上运行，`mini` 是提供服务的电脑的名字，`db` 是服务名：',
          },
          { kind: 'cmd', text: 'whale connect mini/db --listen 127.0.0.1:15432' },
          {
            kind: 'p',
            text: '命令开着的时候，连这台电脑的 `127.0.0.1:15432` 就是连 mini 上的数据库。UDP 服务也是这条命令。两台电脑之间打得通时自动直连，数据不经过中继。',
          },
          { kind: 'h', text: 'SSH' },
          { kind: 'cmd', text: "ssh -o ProxyCommand='whale connect mini/ssh --stdio' alice@mini" },
          {
            kind: 'p',
            text: '经常用就把下面三行写进 `~/.ssh/config`，之后直接 `ssh mini`。`scp`、`rsync` 和编辑器的远程功能也跟着能用。',
          },
          { kind: 'cmd', text: SSH_CONFIG, label: 'SSH 配置', config: true },
          { kind: 'h', text: '凭地址连接' },
          { kind: 'cmd', text: 'whale service address orca' },
          {
            kind: 'p',
            text: '把打印出来的 `wss://` 地址填进应用，对方不用装鲸桥。地址等同于密码，不要发到公开的地方。泄露了就换一个，旧地址立刻作废：`whale service address orca --renew`。',
          },
        ],
      },
      {
        id: 'manage',
        title: '管理设备和服务',
        short: '管理',
        blocks: [
          {
            kind: 'cmds',
            items: [
              { what: '看这台电脑接出了什么', command: 'whale service list' },
              { what: '看账号里全部电脑和服务', command: 'whale service list --all' },
              { what: '改名、改端口', command: 'whale service update web --name site --target 8080' },
              { what: '暂停', command: 'whale service disable web', note: '进行中的连接立刻断开，地址和设置都留着。' },
              { what: '恢复', command: 'whale service enable web' },
              { what: '移除', command: 'whale service remove web', note: '它的地址永久作废。' },
              { what: '看账号里的电脑', command: 'whale device list' },
              { what: '给这台电脑改名', command: 'whale device rename studio' },
            ],
          },
          {
            kind: 'p',
            text: '别的电脑上的服务，在[控制台](/app)里暂停、改名、收紧或删除。新增服务和放宽访问只能在提供服务的那台电脑上做，所以控制台的登录泄露了，也不会让你的服务暴露得更多。',
          },
          {
            kind: 'note',
            tone: 'warn',
            title: '电脑丢了',
            text: '马上在[控制台](/app)里吊销它的密钥：它立刻断开，手里的密钥不能再用。',
          },
        ],
      },
      {
        id: 'check',
        title: '检查状态',
        lead: '连不上的时候，先在**去连的那台电脑**上运行 `whale ping`。不通，再到提供服务的电脑上运行 `whale doctor`，照着没通过的那一行处理。',
        blocks: [
          {
            kind: 'cmds',
            items: [
              { what: '看这台电脑的状态', command: 'whale status', note: '连上了没有，每个服务的目标通不通，这个月的流量用了多少。' },
              { what: '试一条路通不通', command: 'whale ping mini/db', note: '在去连的那台电脑上运行：从这里经中继一直到目标端口。' },
              { what: '查出坏在哪一层', command: 'whale doctor', note: '一层一层检查这台电脑，指出哪一层没通过。' },
              { what: '查网络和时钟', command: 'whale netcheck', note: '到门户和中继的网络、时钟对不对。登录之前就能用。' },
              { what: '看日志', command: 'whale logs -f', note: '持续显示后台服务的日志。' },
            ],
          },
          {
            kind: 'p',
            text: '`whale status` 里服务的状态是“可以访问”才算就绪。“目标没有在运行”说明鲸桥正常，是那个程序没有启动，或者端口不对。',
          },
        ],
      },
      {
        id: 'update',
        title: '更新',
        lead: '安装脚本装的程序默认自动更新：后台服务每隔几小时看一次，核对发布签名，在没有人连接时换上新版本；新版本连不上，就自动换回旧的。',
        blocks: [
          {
            kind: 'cmd',
            text: 'whale update               # 现在就更新\nwhale update --check       # 只看有没有新版本\nwhale update --auto off    # 关掉自动更新，on 打开',
          },
          {
            kind: 'list',
            items: [
              '**Homebrew 装的**：也是运行 `whale update`。它自己去运行 `brew update` 和 `brew upgrade whalebridge`，不用你再敲一遍。新版本发布之后要过一会儿才到 Homebrew；它说“Homebrew 那里还没有”时，稍后再运行一次。',
              '**0.7.0 和更早的版本**遇到 Homebrew 只会提示一句命令。这一次请自己运行 `brew update && brew upgrade whalebridge`，更新之后就不用了。',
              '**软件源（APT、YUM）装的**：随系统的包管理器更新，`whale update` 会告诉你该用哪条命令。',
              '更新之后，后台服务等到没有人连接时才换用新版本。想马上换用：`whale restart`。',
            ],
          },
        ],
      },
      {
        id: 'leave',
        title: '停用、退出登录、卸载',
        short: '停用与卸载',
        lead: '三条命令做的事一条比一条多，先看清楚再选。',
        blocks: [
          {
            kind: 'table',
            head: ['命令', '后台服务', '这台电脑的密钥', '账号里的设备、服务和地址', '怎么恢复'],
            rows: [
              ['`whale stop`', '停止', '保留', '保留', '`whale start`'],
              ['`whale logout`', '停止', '删除', '保留', '`whale login`'],
              ['`whale uninstall`', '删除', '删除', '**永久删除**', '重新安装、登录、接出服务，地址会变'],
            ],
          },
          {
            kind: 'note',
            tone: 'warn',
            title: '不要用删除程序文件代替卸载',
            text: '那样这台电脑还留在你的账号里。Homebrew 和软件源装的，先运行 `whale uninstall`，再用包管理器卸载程序本身。',
          },
        ],
      },
      {
        id: 'more',
        title: '还想知道更多',
        short: '更多文档',
        plain: true,
        blocks: [
          {
            kind: 'links',
            items: [
              { label: '完整的使用指南', href: DOCS + 'guide.md', note: '这一页的详细版：每一步的细节、直连、UDP、文件位置和隐私' },
              { label: '命令行参考', href: DOCS + 'cli.md', note: '每条命令的全部选项、输出和退出码' },
              { label: '故障排查', href: DOCS + 'troubleshooting.md', note: '按看到的提示查原因和办法' },
              { label: '安全模型', href: DOCS + 'security.md', note: '中继看得到什么、看不到什么，门户记下了什么' },
              { label: '自建门户和中继', href: DOCS + 'self-hosting.md', note: '在自己的服务器上运行整套服务' },
              { label: '命令与 API 说明', href: '/setup.md', note: '这个门户给程序和 AI 助手读的说明，纯文本' },
            ],
          },
        ],
      },
    ],
  },
  en: {
    docTitle: 'Guide · WhaleBridge',
    navAria: 'Page navigation',
    navHome: 'Home',
    navGuide: 'Guide',
    eyebrow: 'From installing to uninstalling',
    title: 'How to use WhaleBridge',
    lead: 'Go through it in order once and you are up and running. Everything on a grey background is a command: copy it with the button on its right and run it in a terminal.',
    tocLabel: 'On this page',
    footerHome: 'Home',
    sections: [
      {
        id: 'install',
        title: 'Install',
        lead: 'Install it once on every computer that uses WhaleBridge: the one that offers a service, and the one that connects to it. People who only open a web service in a browser install nothing.',
        blocks: [
          {
            kind: 'tabs',
            label: 'Ways to install',
            tabs: [
              {
                id: 'script',
                label: 'macOS · Linux',
                blocks: [
                  { kind: 'cmd', text: '{install}', label: 'install command' },
                  {
                    kind: 'p',
                    text: 'No administrator rights needed. The program goes to `~/.local/bin/whale`. Open a new terminal afterwards so that the `whale` command is found.',
                  },
                ],
              },
              {
                id: 'brew',
                label: 'Homebrew',
                blocks: [
                  { kind: 'cmd', text: 'brew install birditch/tap/whalebridge', label: 'Homebrew install command' },
                  {
                    kind: 'p',
                    text: 'Works on macOS and Linux. To update later you still run `whale update`, which has Homebrew do it; see “Update” below.',
                  },
                ],
              },
              {
                id: 'apt',
                label: 'Debian · Ubuntu',
                blocks: [
                  { kind: 'cmd', text: APT, label: 'install commands for the APT source' },
                  {
                    kind: 'p',
                    text: 'Suited to servers: the background service belongs to the machine and runs from boot, with nobody signed in. After installing, write the login of the next step as `sudo whale --system login`. It is updated together with the system.',
                  },
                ],
              },
              {
                id: 'dnf',
                label: 'Fedora · RHEL',
                blocks: [
                  { kind: 'cmd', text: DNF, label: 'install commands for the YUM source' },
                  {
                    kind: 'p',
                    text: 'Suited to servers: the background service belongs to the machine and runs from boot, with nobody signed in. After installing, write the login of the next step as `sudo whale --system login`. It is updated together with the system.',
                  },
                ],
              },
              {
                id: 'windows',
                label: 'Windows',
                blocks: [
                  { kind: 'cmd', text: POWERSHELL, label: 'PowerShell install command' },
                  { kind: 'p', text: 'Run it in PowerShell. Scoop works as well:' },
                  { kind: 'cmd', text: SCOOP, label: 'Scoop install commands' },
                  {
                    kind: 'note',
                    tone: 'warn',
                    title: 'The Windows version is experimental',
                    text: 'After signing in from an ordinary terminal there is no automatic background service: you keep `whale daemon` running yourself, and it does not update by itself.',
                  },
                ],
              },
            ],
          },
          { kind: 'p', text: 'Afterwards, look at the version to see that the command works:' },
          { kind: 'cmd', text: 'whale version' },
        ],
      },
      {
        id: 'login',
        title: 'Sign in',
        lead: 'This puts the computer into your account. Only computers in the same account can connect to each other.',
        blocks: [
          { kind: 'cmd', text: '{login}', label: 'login command' },
          {
            kind: 'list',
            items: [
              'The terminal opens a browser, or shows an address. Any device may open that address.',
              'Sign in with GitHub on the page, **check that the code on the page is the one in the terminal**, then approve. The code is good for 10 minutes.',
              'Once approved, `whale` installs its background service and starts it. From then on it runs whenever you are signed in to the system; there is nothing more to do.',
            ],
          },
          {
            kind: 'note',
            tone: 'warn',
            title: 'Only approve a login you have just started yourself',
            text: 'Refuse every link and code somebody else sends you: approving one lets their computer into your account.',
          },
          { kind: 'p', text: 'Give the computer a short name that is easy to remember. Later commands use it:' },
          { kind: 'cmd', text: 'whale login --name mini' },
          {
            kind: 'p',
            text: 'A server without a browser needs no special setting: run the same command and open the address it shows on a phone or another computer.',
          },
        ],
      },
      {
        id: 'expose',
        title: 'Offer a service',
        lead: 'Run this on **the computer that offers the service**. Others can reach what you name here and nothing else; a port you did not offer cannot be touched by anybody.',
        blocks: [
          {
            kind: 'cmds',
            items: [
              { what: 'SSH login', command: 'whale service add ssh', note: 'First looks whether port 22 of this computer is SSH. If not, it says what it saw and asks you for the port.' },
              { what: 'SSH on another port', command: 'whale service add ssh 2222', note: 'A port you write is taken as written.' },
              { what: 'A web app or dev server', command: 'whale service add web 3000', note: 'You get an `https://` address that by default only you can open, after signing in.' },
              { what: 'A database, any TCP', command: 'whale service add tcp 5432 --name db', note: 'The database keeps its own password.' },
              { what: 'A game server, any UDP', command: 'whale service add udp 27015 --name game', note: 'Only for the computers in your own account.' },
              { what: 'A NAS on the local network', command: 'whale service add nas 192.168.1.20:5000 --allow-lan', note: 'A target on another machine of the local network needs `--allow-lan`.' },
              { what: 'Remote desktop', command: 'whale service add rdp', note: 'Windows Remote Desktop, port 3389. For VNC and macOS Screen Sharing use `vnc`.' },
              { what: 'Orca', command: 'whale service add orca', note: 'The whole procedure is in [the Orca scenario on the home page](/#scenarios).' },
            ],
          },
          { kind: 'p', text: 'All templates and their defaults:' },
          { kind: 'cmd', text: 'whale service templates' },
          {
            kind: 'list',
            items: [
              'WhaleBridge only connects to the program; it does not start it. Have it running on this computer first, then offer it.',
              'A service is named after its template by default, and two on one computer cannot share a name. To offer a second one of a kind, give it another name with `--name`.',
              'Not signed in yet? `whale up web 3000` signs in and offers the service in one command.',
            ],
          },
        ],
      },
      {
        id: 'modes',
        title: 'Who can reach it',
        lead: 'Every service has one way of access, which decides who can use it. The template has chosen a default, and you can change it.',
        blocks: [
          {
            kind: 'table',
            head: ['Way of access', 'Who can use it', 'How they use it', 'Suited to'],
            rows: [
              ['`private`', 'The other computers in your account', 'That computer has `whale` too, is signed in to the same account, and runs `whale connect`', 'SSH, databases, remote desktop, UDP'],
              ['`login`', 'Only you', 'Open the address in a browser on any computer or phone and sign in with your GitHub account', 'Web pages for your own eyes'],
              ['`link`', 'Anybody who has the address. The address is as good as a password', 'Put the `wss://` address into an app that speaks WebSocket', 'Apps like Orca that only take an address'],
              ['`public`', 'Anybody on the internet', 'Open the address in a browser', 'A website that is meant for everybody'],
            ],
          },
          {
            kind: 'noweb',
            title: 'This hub has no domain for web services yet',
            text: 'So `login` and `public` cannot be used for now: the `web` template is offered as `private`, reached with `whale connect`.',
          },
          { kind: 'p', text: 'The way of access can only be changed on the computer that offers the service:' },
          {
            kind: 'cmd',
            text: 'whale service update web --mode public            # public: warns first and asks you to confirm\nwhale service update web --mode login             # take it back: only you, signed in\nwhale service update db --allow laptop,office-mac # a private service for these two computers only',
          },
          {
            kind: 'note',
            tone: 'warn',
            title: 'Think before making something public',
            text: '`public` has no barrier at all. Do not make admin panels, web terminals, database admin pages or dev servers public: they tend to trust whoever arrives, and opening one hands over the computer.',
          },
        ],
      },
      {
        id: 'reach',
        title: 'Reach a service',
        lead: 'Web pages open in a browser. Everything else is reached from another computer that has `whale`.',
        blocks: [
          { kind: 'h', text: 'Web pages: open them in a browser' },
          {
            kind: 'p',
            text: '**Who can use it**: with `login` only you, with `public` everybody. The other side installs nothing. On the computer that offers the service, look up the address:',
          },
          { kind: 'cmd', text: 'whale service address web' },
          {
            kind: 'p',
            text: 'It prints an `https://` address; on the official hub it looks like `https://web-ab12cd34.t.whalebridge.dev`. Open it in a browser. A `login` address first has you sign in with GitHub, and that holds for 12 hours.',
          },
          { kind: 'h', text: 'Other services: open a local port on the other computer' },
          {
            kind: 'p',
            text: '**Who can use it**: the other computers in your account. Run this on **the computer that connects**; `mini` is the name of the computer offering the service and `db` the name of the service:',
          },
          { kind: 'cmd', text: 'whale connect mini/db --listen 127.0.0.1:15432' },
          {
            kind: 'p',
            text: 'While the command runs, connecting to `127.0.0.1:15432` on this computer is connecting to the database on mini. UDP services use the same command. Where the two computers can reach each other they connect directly, and the data does not pass the relay.',
          },
          { kind: 'h', text: 'SSH' },
          { kind: 'cmd', text: "ssh -o ProxyCommand='whale connect mini/ssh --stdio' alice@mini" },
          {
            kind: 'p',
            text: 'If you use it often, put the three lines below into `~/.ssh/config` and simply type `ssh mini` from then on. `scp`, `rsync` and the remote features of editors work with it too.',
          },
          { kind: 'cmd', text: SSH_CONFIG, label: 'SSH configuration', config: true },
          { kind: 'h', text: 'Connecting by address' },
          { kind: 'cmd', text: 'whale service address orca' },
          {
            kind: 'p',
            text: 'Put the `wss://` address it prints into the app; the other side does not need WhaleBridge. The address is as good as a password, so do not post it anywhere public. If it leaks, get a new one, and the old one stops working at once: `whale service address orca --renew`.',
          },
        ],
      },
      {
        id: 'manage',
        title: 'Manage devices and services',
        short: 'Manage',
        blocks: [
          {
            kind: 'cmds',
            items: [
              { what: 'See what this computer offers', command: 'whale service list' },
              { what: 'See every computer and service in the account', command: 'whale service list --all' },
              { what: 'Rename, change the port', command: 'whale service update web --name site --target 8080' },
              { what: 'Pause', command: 'whale service disable web', note: 'Connections in progress are closed at once; the address and the settings stay.' },
              { what: 'Resume', command: 'whale service enable web' },
              { what: 'Remove', command: 'whale service remove web', note: 'Its address is gone for good.' },
              { what: 'See the computers in the account', command: 'whale device list' },
              { what: 'Rename this computer', command: 'whale device rename studio' },
            ],
          },
          {
            kind: 'p',
            text: 'Services of other computers are paused, renamed, narrowed or removed in [the console](/app). Adding a service and widening access can only be done on the computer that offers it, so a leaked console login cannot expose your services any further.',
          },
          {
            kind: 'note',
            tone: 'warn',
            title: 'A computer was lost',
            text: 'Revoke its key in [the console](/app) right away: it is disconnected at once, and the key it holds is of no use any more.',
          },
        ],
      },
      {
        id: 'check',
        title: 'Check the state',
        lead: 'When a connection fails, first run `whale ping` on **the computer that connects**. If that fails, run `whale doctor` on the computer offering the service and deal with the line that did not pass.',
        blocks: [
          {
            kind: 'cmds',
            items: [
              { what: 'See how this computer is doing', command: 'whale status', note: 'Whether it is connected, whether the target of each service answers, how much traffic was used this month.' },
              { what: 'Try whether one way works', command: 'whale ping mini/db', note: 'Run it on the computer that connects: from there through the relay to the target port.' },
              { what: 'Find the layer that is broken', command: 'whale doctor', note: 'Checks this computer layer by layer and names the one that did not pass.' },
              { what: 'Check the network and the clock', command: 'whale netcheck', note: 'The network to the hub and the relay, and the clock. Works before signing in.' },
              { what: 'Read the log', command: 'whale logs -f', note: 'Follows the log of the background service.' },
            ],
          },
          {
            kind: 'p',
            text: 'A service is ready when `whale status` shows it as “可以访问” (can be reached). “目标没有在运行” (the target is not running) means WhaleBridge is fine and that program is not started, or the port is wrong.',
          },
        ],
      },
      {
        id: 'update',
        title: 'Update',
        lead: 'A program installed by the install script updates itself by default: the background service looks every few hours, checks the release signature, and swaps in the new version when nobody is connected. If the new version cannot connect, it goes back to the old one by itself.',
        blocks: [
          {
            kind: 'cmd',
            text: 'whale update               # update now\nwhale update --check       # only see whether there is a new version\nwhale update --auto off    # turn automatic updates off; on turns them on',
          },
          {
            kind: 'list',
            items: [
              '**Installed with Homebrew**: run `whale update` all the same. It runs `brew update` and `brew upgrade whalebridge` by itself, so you do not have to type them. A new release takes a while to reach Homebrew; when the command says “Homebrew 那里还没有” (Homebrew does not have it yet), run it again later.',
              '**Version 0.7.0 and earlier** only show a command when they meet Homebrew. This once, run `brew update && brew upgrade whalebridge` yourself; after that update you no longer have to.',
              '**Installed from the package source (APT, YUM)**: updated by the package manager of the system. `whale update` tells you which command to use.',
              'After an update, the background service waits until nobody is connected before it takes up the new version. To take it up right away: `whale restart`.',
            ],
          },
        ],
      },
      {
        id: 'leave',
        title: 'Stop, sign out, uninstall',
        short: 'Stop & uninstall',
        lead: 'Each of the three commands does more than the one before it. Look closely before choosing.',
        blocks: [
          {
            kind: 'table',
            head: ['Command', 'Background service', 'The key of this computer', 'The device, services and addresses in the account', 'How to get back'],
            rows: [
              ['`whale stop`', 'Stopped', 'Kept', 'Kept', '`whale start`'],
              ['`whale logout`', 'Stopped', 'Deleted', 'Kept', '`whale login`'],
              ['`whale uninstall`', 'Removed', 'Deleted', '**Deleted for good**', 'Install, sign in and offer the services again; the addresses change'],
            ],
          },
          {
            kind: 'note',
            tone: 'warn',
            title: 'Do not delete the program file in place of uninstalling',
            text: 'The computer would stay in your account. Where Homebrew or a package source installed it, run `whale uninstall` first, then remove the program itself with the package manager.',
          },
        ],
      },
      {
        id: 'more',
        title: 'Reading on',
        short: 'More documents',
        plain: true,
        blocks: [
          {
            kind: 'links',
            items: [
              { label: 'The complete guide', href: DOCS + 'en/guide.md', note: 'This page in full: the details of every step, direct connections, UDP, where files are, and privacy' },
              { label: 'Command line reference', href: DOCS + 'en/cli.md', note: 'Every option of every command, its output and exit status' },
              { label: 'Troubleshooting', href: DOCS + 'en/troubleshooting.md', note: 'Look up a message to find the cause and what to do' },
              { label: 'Security model', href: DOCS + 'en/security.md', note: 'What the relay can and cannot see, and what the hub records' },
              { label: 'Self-hosting the hub and relay', href: DOCS + 'en/self-hosting.md', note: 'Running the whole service on a server of your own' },
              { label: 'CLI & API guide', href: '/setup.md', note: 'What this hub tells programs and AI assistants, as plain text' },
            ],
          },
        ],
      },
    ],
  },
}
