import type { Metadata } from 'next'
import '@/home/home.css'
import { KINDS, MODES, PLATFORMS } from '@/home/content'
import { Enter, Figures, Invite, Notice, NoWeb, Source, Steps, Version } from '@/home/live'
import { Brand } from '@/parts/brand'
import { Footer } from '@/parts/footer'

export const metadata: Metadata = {
  title: '鲸桥 WhaleBridge · 访问自己设备上的服务',
  description:
    '鲸桥是一条安全隧道：把你自己设备上的 SSH、网页、API、WebSocket、NAS 或任意 TCP、UDP 服务，接给你允许的人。设备只向外连接，不开端口，不需要公网 IP。',
}

export default function Home() {
  return (
    <>
      <a className="skip" href="#main">
        跳到主要内容
      </a>
      <header>
        <div className="wrap bar">
          <Brand />
          <nav aria-label="页面分区">
            <a href="#modes">访问方式</a>
            <a href="#start">开始使用</a>
            <a href="#trust">安全边界</a>
            <a href="#platforms">支持的平台</a>
          </nav>
        </div>
      </header>
      <main id="main" tabIndex={-1}>
        <div className="hero">
          <div className="wrap">
            <Notice />
            <h1>
              <span>不开端口，</span>
              <span>访问自己设备上的服务</span>
            </h1>
            <p className="lead">
              鲸桥是一条安全隧道。在电脑或服务器上运行 <code>whale</code>
              ，写明要接出哪个服务：SSH、网页、API、WebSocket、NAS，或任意 TCP、UDP
              端口，再决定谁能访问它。设备只向外连接中继，不需要公网 IP，也不用改路由器。
            </p>
            <div className="acts">
              <Enter />
              <a className="btn" href="#start">
                查看安装步骤
              </a>
            </div>
            <Invite />
            <ol className="path" aria-label="一次访问经过的路径">
              <li className="node">
                <b>访问者</b>
                <small>你的另一台设备，或浏览器</small>
              </li>
              <li className="hop">TLS</li>
              <li className="node mid">
                <b>中继</b>
                <small>核对访问权限，转发数据</small>
              </li>
              <li className="hop">
                TLS 1.3 双向认证，
                <br />
                由设备向外连接
              </li>
              <li className="node">
                <b>你的设备</b>
                <small>whale 接到你写明的那个端口</small>
              </li>
            </ol>
          </div>
        </div>
        <div className="wrap">
          <section id="modes">
            <h2>每个服务单独决定谁能访问</h2>
            <p className="lead">放宽访问范围只能在提供服务的那台设备上操作，网页控制台和 API 密钥只能收紧。</p>
            <div className="card">
              <table>
                <thead>
                  <tr>
                    <th scope="col">访问方式</th>
                    <th scope="col">谁能访问</th>
                    <th scope="col">适用的服务</th>
                    <th scope="col">访问者需要什么</th>
                  </tr>
                </thead>
                <tbody>
                  {MODES.map((m) => (
                    <tr key={m.mode}>
                      <th scope="row">
                        {m.name} <code>{m.mode}</code>
                      </th>
                      <td data-l="谁能访问">{m.who}</td>
                      <td data-l="适用的服务">{m.services}</td>
                      <td data-l="访问者需要什么">{m.needs}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <NoWeb />
          </section>
          <section id="start">
            <h2>开始使用</h2>
            <p className="lead">在提供服务的那台设备上操作。安装不需要管理员权限。</p>
            <Steps />
            <div className="card kinds">
              <h3>其他服务的写法</h3>
              <dl>
                {KINDS.map(([what, command]) => (
                  <div key={what}>
                    <dt>{what}</dt>
                    <dd>
                      <code>{command}</code>
                    </dd>
                  </div>
                ))}
              </dl>
              <p className="dim">
                运行 <code>whale service templates</code> 可列出全部模板。脚本和 AI 助手请看
                <a href="/setup.md">命令与 API 说明</a>。
              </p>
            </div>
          </section>
          <section id="trust">
            <h2>安全边界</h2>
            <p className="lead">
              数据一般要经过中继，中继是路径上的一站。你自己的两台电脑打得通时会直接相连，那时数据不经过中继。鲸桥本身不提供端到端加密。
            </p>
            <div className="two">
              <div className="card">
                <h3>由鲸桥保证</h3>
                <ul>
                  <li>设备只向外连接，不监听公网端口。</li>
                  <li>设备与中继之间使用 TLS 1.3，双方互相验证证书。设备的私钥在本机生成，不会离开设备。</li>
                  <li>
                    一个服务只通向你写明的一个目标。默认只能是本机，局域网目标需要加 <code>--allow-lan</code>
                    ，公网地址一律拒绝。
                  </li>
                  <li>中继不知道服务接到哪个地址和端口，这只记在设备上。</li>
                  <li>随时可以暂停服务、更换地址或吊销一台设备的密钥，相关连接会立即断开。</li>
                </ul>
              </div>
              <div className="card">
                <h3>中继能看到什么</h3>
                <ul>
                  <li>
                    <b>所有服务：</b>设备和服务的名字、连接时间、来源 IP 和流量大小。
                  </li>
                  <li>
                    <b>私有服务：</b>中继原样转发字节，不解析内容。但 TLS
                    在中继这一站解开再加密，服务自己不加密时，中继在技术上能读到内容。SSH 这类自带加密的协议不受影响。
                  </li>
                  <li>
                    <b>登录后访问、公开：</b>HTTPS 到中继为止，中继会处理明文的网页请求，和普通反向代理一样。
                  </li>
                  <li>
                    <b>凭地址访问：</b>同样在中继处解开 TLS，应用需要自己验证连接者。
                  </li>
                  <li>
                    <b>直连：</b>用 <code>whale connect</code>{' '}
                    连接时，两台电脑打得通就直接相连，数据不经过中继，中继只知道它们连上了；打不通照旧经中继。两台电脑凭门户签发的证书互相确认，所以这不是防备门户运营者的办法。
                  </li>
                  <li>不能让中继读到的内容，请使用私有方式，并让服务自己加密。</li>
                </ul>
              </div>
            </div>
          </section>
          <section id="platforms">
            <h2>支持的平台</h2>
            <p className="lead">每个系统都提供 amd64 和 arm64 两种程序。</p>
            <div className="card">
              <table>
                <thead>
                  <tr>
                    <th scope="col">系统</th>
                    <th scope="col">安装</th>
                    <th scope="col">后台运行</th>
                  </tr>
                </thead>
                <tbody>
                  {PLATFORMS.map((p) => (
                    <tr key={p.system}>
                      <th scope="row">{p.system}</th>
                      <td data-l="安装">{p.install}</td>
                      <td data-l="后台运行">{p.background}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
          <section aria-labelledby="sumT">
            <h2 id="sumT">这个中继现在的情况</h2>
            <Figures />
          </section>
        </div>
      </main>
      <Footer>
        <span>
          鲸桥 WhaleBridge <Version />
        </span>
        <a href="/setup.md">命令与 API 说明</a>
        <Source />
      </Footer>
    </>
  )
}
