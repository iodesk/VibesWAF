import { useRef, useState } from 'react'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Plus, Trash2, ArrowRightLeft, Info, ShieldCheck } from 'lucide-react'
import { useSSLCertificates } from '@/hooks/ssl/useSSLCertificates'
import type { AppCreateRequest, AppConfig, Upstream } from '@/lib/api-client'

function TagInput({ tags, onChange, placeholder, uppercase }: {
  tags: string[]
  onChange: (tags: string[]) => void
  placeholder?: string
  uppercase?: boolean
}) {
  const [input, setInput] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)

  const addTag = (raw: string) => {
    const val = uppercase ? raw.trim().toUpperCase() : raw.trim()
    if (val && !tags.includes(val)) onChange([...tags, val])
    setInput('')
  }

  const removeTag = (tag: string) => onChange(tags.filter(t => t !== tag))

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter' || e.key === ',') {
      e.preventDefault()
      addTag(input)
    } else if (e.key === 'Backspace' && input === '' && tags.length > 0) {
      removeTag(tags[tags.length - 1])
    }
  }

  return (
    <div
      className="flex flex-wrap gap-1.5 min-h-9 w-full rounded-lg border border-input bg-background px-2.5 py-1.5 cursor-text"
      onClick={() => inputRef.current?.focus()}
    >
      {tags.map(tag => (
        <span
          key={tag}
          className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-primary/10 text-primary text-sm font-mono font-semibold border border-primary/20"
        >
          {tag}
          <button
            type="button"
            onClick={(e) => { e.stopPropagation(); removeTag(tag) }}
            className="text-primary/60 hover:text-primary leading-none"
          >×</button>
        </span>
      ))}
      <input
        ref={inputRef}
        value={input}
        onChange={(e) => setInput(e.target.value)}
        onKeyDown={handleKeyDown}
        onBlur={() => { if (input.trim()) addTag(input) }}
        placeholder={tags.length === 0 ? placeholder : ''}
        className="flex-1 min-w-20 bg-transparent text-xs font-mono outline-none placeholder:text-muted-foreground"
      />
    </div>
  )
}

export { TagInput }

interface BasicTabProps {
  formData: AppCreateRequest
  isEdit: boolean
  setFormData: React.Dispatch<React.SetStateAction<AppCreateRequest>>
  updateConfig: (key: keyof AppConfig, value: any) => void
}

function buildStreamTemplate(domain: string, listenPort: number | string, backendPort: number | string, _upstreamHost: string, _upstreamPort: number | string, scheme: string): string {
  const lp = listenPort || 'PORT_AUTO'
  const bp = backendPort || 'PORT_AUTO'
  const d = domain || 'DOMAIN'
  const udpLine = scheme === 'udp' ? ' udp' : ''

  const upstreamName = d.replace(/\./g, '_').replace(/-/g, '_')

  return `# app: ${d}
upstream ${upstreamName} {
    server 127.0.0.1:${bp};
}

server {
    listen ${lp} ssl${udpLine};
    ssl_certificate     /opt/certs/${d}/fullchain.pem;
    ssl_certificate_key /opt/certs/${d}/key.pem;
    proxy_pass ${upstreamName};
    proxy_connect_timeout 10s;
        proxy_timeout 10s;
}`
}

export function BasicTab({ formData, isEdit, setFormData, updateConfig }: BasicTabProps) {
  const [idManuallyEdited, setIdManuallyEdited] = useState(false)
  const { certificates } = useSSLCertificates()

  const sslMode = formData.config.ssl_mode || 'auto'
  const availableCerts = certificates.filter(c => c.status === 'valid' || c.status === 'expiring_soon')

  const generateIdFromDomain = (domain: string): string => {
    if (!domain) return ''
    return domain
      .toLowerCase()
      .replace(/[^a-z0-9.-]/g, '')
      .replace(/\./g, '-')
      .replace(/-+/g, '-')
      .replace(/^-|-$/g, '')
  }

  const generateRandomId = (): string => {
    const hex = Array.from(crypto.getRandomValues(new Uint8Array(4)))
      .map(b => b.toString(16).padStart(2, '0'))
      .join('')
    return 'app-' + hex
  }

  const handleDomainChange = (domain: string) => {
    setFormData(prev => {
      const next = { ...prev, domain }
      if (!isEdit && !idManuallyEdited) {
        next.id = generateIdFromDomain(domain) || ''
      }
      return next
    })
  }

  const handleIdChange = (id: string) => {
    setIdManuallyEdited(true)
    setFormData(prev => ({ ...prev, id }))
  }

  const handleGenerateClick = () => {
    const generated = formData.domain
      ? generateIdFromDomain(formData.domain)
      : generateRandomId()
    setFormData(prev => ({ ...prev, id: generated }))
    setIdManuallyEdited(true)
  }
  const addUpstream = () => {
    updateConfig('upstreams', [
      ...formData.config.upstreams,
      { scheme: 'http', host: '', port: 80, weight: 1, enabled: true } as Upstream,
    ])
  }

  const removeUpstream = (index: number) => {
    if (formData.config.upstreams.length <= 1) return
    const next = [...formData.config.upstreams]
    next.splice(index, 1)
    updateConfig('upstreams', next)
  }

  const handleUpstreamChange = (index: number, field: keyof Upstream, value: any) => {
    const next = [...formData.config.upstreams]
    next[index] = { ...next[index], [field]: value }
    updateConfig('upstreams', next)
  }

  const isStream = formData.config.upstreams.length > 0 &&
    (formData.config.upstreams[0].scheme === 'tcp' || formData.config.upstreams[0].scheme === 'udp')

  const streamScheme = isStream ? formData.config.upstreams[0].scheme : 'tcp'
  const streamUpstream = isStream ? formData.config.upstreams[0] : null

  const streamTemplate = buildStreamTemplate(
    formData.domain,
    formData.config.listen_port || '',
    formData.config.backend_port || '',
    streamUpstream?.host || '',
    streamUpstream?.port || '',
    streamScheme
  )

  return (
    <div className="max-w-2xl space-y-8">
      {/* Identity */}
      <div className="space-y-3">
        <h2 className="text-sm font-semibold text-foreground">Application Identity</h2>
        <Card className="shadow-none border-border">
          <CardContent className="p-6 space-y-5">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-5">
              <div className="space-y-2">
                <Label className="font-bold text-muted-foreground">App Name *</Label>
                <div className="flex gap-2">
                  <Input
                    disabled={isEdit}
                    value={formData.id}
                    onChange={(e) => handleIdChange(e.target.value)}
                    placeholder="auto generated from domain"
                    className="border-input bg-muted/30 font-mono text-xs disabled:opacity-60 flex-1"
                  />
                  {!isEdit && (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={handleGenerateClick}
                      className="h-9 px-2.5 text-sm font-medium shrink-0"
                      title="Generate from domain or random"
                    >
                      Gen
                    </Button>
                  )}
                </div>
                {!isEdit && <p className="text-sm text-muted-foreground">Auto generated from domain. Click Gen for random.</p>}
              </div>
              <div className="space-y-2">
                <Label className="font-bold text-muted-foreground">Domain *</Label>
                <Input
                  value={formData.domain}
                  onChange={(e) => handleDomainChange(e.target.value)}
                  placeholder="e.g. api.example.com"
                  className="border-input font-semibold text-sm"
                />
              </div>
            </div>
            <div className="space-y-2">
              <Label className="font-bold text-muted-foreground">Redirect Root</Label>
              <Input
                value={formData.config.root_redirect || ''}
                onChange={(e) => updateConfig('root_redirect', e.target.value)}
                placeholder="/login?key=value (optional)"
                className="border-input font-mono text-xs"
              />
              <p className="text-sm text-muted-foreground">302 redirect / to this path. Useful for auto-login pages.</p>
            </div>
            <div className="space-y-2">
              <Label className="font-bold text-muted-foreground">Description</Label>
              <Input
                value={formData.description || ''}
                onChange={(e) => setFormData(prev => ({ ...prev, description: e.target.value }))}
                placeholder="e.g. API gateway"
                className="border-input text-sm"
              />
              <p className="text-sm text-muted-foreground">Optional. Helps identify this app in the list.</p>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Upstreams */}
      <div className="space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="text-sm font-semibold text-foreground">Origin Upstreams</h2>
          <Button type="button" variant="outline" size="sm" onClick={addUpstream} className="h-7 text-sm font-medium btn-primary text-primary-foreground hover:opacity-90 px-2">
            <Plus className="w-3 h-3 mr-1" /> Add Server
          </Button>
        </div>
        <Card className="shadow-none border-border">
          <CardContent className="p-6 space-y-3">
            {formData.config.upstreams.map((u, index) => (
              <div
                key={index}
                className={`p-3 rounded-xl border transition-all ${
                  u.enabled !== false ? 'bg-muted/30 border-border' : 'bg-muted/10 border-border opacity-50'
                }`}
              >
                <div className="grid grid-cols-12 gap-2 items-end">
                  <div className="col-span-3 space-y-1">
                    <Label className="font-bold text-muted-foreground">Scheme</Label>
                    <select
                      className="flex h-8 w-full rounded-lg border border-input bg-background px-2 py-0 text-xs font-semibold text-foreground"
                      value={u.scheme}
                      onChange={(e) => handleUpstreamChange(index, 'scheme', e.target.value)}
                    >
                      <option value="http">HTTP</option>
                      <option value="https">HTTPS</option>
                      <option value="tcp">TCP</option>
                      <option value="udp">UDP</option>
                    </select>
                  </div>
                  <div className="col-span-6 space-y-1">
                    <Label className="font-bold text-muted-foreground">Host / IP</Label>
                    <Input
                      placeholder="127.0.0.1 or example.com"
                      value={u.host}
                      onChange={(e) => handleUpstreamChange(index, 'host', e.target.value)}
                      className="h-8 text-xs border-input"
                    />
                  </div>
                  <div className="col-span-2 space-y-1">
                    <Label className="font-bold text-muted-foreground">Port</Label>
                    <Input
                      type="number"
                      placeholder="8080"
                      value={u.port}
                      onChange={(e) => handleUpstreamChange(index, 'port', parseInt(e.target.value) || 0)}
                      className="h-8 text-xs border-input"
                    />
                  </div>
                  <div className="col-span-1 flex justify-center pb-0.5">
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="h-8 w-8 text-muted-foreground hover:text-foreground hover:bg-muted"
                      onClick={() => removeUpstream(index)}
                      disabled={formData.config.upstreams.length <= 1}
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </Button>
                  </div>
                </div>
                <div className="flex items-center justify-between mt-2 pt-2 border-t border-border">
                  <div className="flex items-center gap-2">
                    <Label className="font-bold text-muted-foreground shrink-0">Weight</Label>
                    <div className="flex items-center border border-input rounded-lg overflow-hidden h-7">
                      <button
                        type="button"
                        className="w-6 h-full flex items-center justify-center text-muted-foreground hover:bg-muted hover:text-foreground transition-colors text-sm font-bold select-none"
                        onClick={() => handleUpstreamChange(index, 'weight', Math.max(1, (u.weight ?? 1) - 1))}
                      >−</button>
                      <span className="w-7 text-center text-xs font-mono font-medium text-foreground border-x border-input h-full flex items-center justify-center">
                        {u.weight ?? 1}
                      </span>
                      <button
                        type="button"
                        className="w-6 h-full flex items-center justify-center text-muted-foreground hover:bg-muted hover:text-foreground transition-colors text-sm font-bold select-none"
                        onClick={() => handleUpstreamChange(index, 'weight', Math.min(100, (u.weight ?? 1) + 1))}
                      >+</button>
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <Label className="font-bold text-muted-foreground shrink-0">Enabled</Label>
                    <Switch
                      checked={u.enabled !== false}
                      onCheckedChange={(c) => handleUpstreamChange(index, 'enabled', c)}
                    />
                  </div>
                </div>
              </div>
            ))}

            {formData.config.upstreams.every(u => u.enabled === false) && (
              <div className="flex items-start gap-2 p-3 bg-destructive/5 rounded-lg border border-destructive/20">
                <Info className="w-4 h-4 text-destructive mt-0.5 shrink-0" />
                <p className="text-xs text-destructive">At least one upstream must be enabled.</p>
              </div>
            )}

            {formData.config.upstreams.length > 1 && (
              <div className="mt-2 p-3 bg-muted/50 rounded-lg border border-border">
                <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                  <div className="flex items-center gap-3">
                    <div className="w-7 h-7 rounded bg-muted flex items-center justify-center shrink-0">
                      <ArrowRightLeft className="w-3.5 h-3.5 text-muted-foreground" />
                    </div>
                    <div>
                      <Label className="font-bold text-primary">Load Balancing</Label>
                      <p className="text-sm text-muted-foreground">Traffic distribution strategy</p>
                    </div>
                  </div>
                  <select
                    className="flex h-8 w-full sm:w-44 rounded-lg border border-primary bg-background px-3 py-1 text-xs font-bold text-primary focus:ring-2 focus:ring-primary outline-none"
                    value={formData.config.lb_method}
                    onChange={(e) => updateConfig('lb_method', e.target.value)}
                  >
                    <option value="round-robin">Round Robin</option>
                    <option value="least-conn">Least Connections</option>
                    <option value="ip-hash">IP Hash</option>
                  </select>
                </div>
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Stream Configuration (TCP/UDP only) */}
      {isStream && (
        <div className="space-y-3">
          <h2 className="text-sm font-semibold text-foreground">Stream Configuration</h2>
          <Card className="shadow-none border-border">
            <CardContent className="p-6 space-y-4">
              <div className="flex items-start gap-3 p-3 bg-muted/50 rounded-lg border border-border">
                <Info className="w-4 h-4 text-muted-foreground mt-0.5 shrink-0" />
                <p className="text-xs text-foreground leading-relaxed font-medium">
                  Clients connect via{' '}
                  <code className="px-1 py-0.5 bg-muted rounded text-sm font-mono font-bold">
                    {formData.domain || 'domain.com'}:{formData.config.listen_port || 'auto'}
                  </code>
                  {' '}&rarr; Nginx &rarr; Go backend &rarr; upstream
                </p>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                <div className="space-y-2">
                  <Label className="font-bold text-muted-foreground">Listen Port (Nginx Public)</Label>
                  <Input
                    type="number"
                    value={formData.config.listen_port || ''}
                    onChange={(e) => updateConfig('listen_port', parseInt(e.target.value) || 0)}
                    placeholder="10000-19999 (leave empty for auto)"
                    className="h-9 text-xs border-input"
                    min={10000}
                    max={19999}
                  />
                  <p className="text-sm text-muted-foreground">Nginx listens here. Clients connect to this port. Range 10000-19999.</p>
                </div>
                <div className="space-y-2">
                  <Label className="font-bold text-muted-foreground">Backend Port (Go Internal)</Label>
                  <div className="flex items-center gap-2">
                    <Input
                      type="number"
                      value={formData.config.backend_port || ''}
                      onChange={(e) => updateConfig('backend_port', parseInt(e.target.value) || 0)}
                      placeholder="40000-49999 (leave empty for auto)"
                      className="h-9 text-xs border-input"
                      min={40000}
                      max={49999}
                    />
                  </div>
                  <p className="text-sm text-muted-foreground">Go WAF proxy listens here internally. Nginx proxies to 127.0.0.1:(backend_port). Range 40000-49999.</p>
                </div>
              </div>

              {/* Flow preview */}
              <div className="flex items-center gap-2 text-sm font-mono text-muted-foreground bg-muted/50 rounded-lg border border-border p-3">
                <span className="font-medium text-foreground">Client</span>
                <span>&rarr;</span>
                <span className="text-primary font-medium">{formData.domain || 'domain'}:{formData.config.listen_port || '?'}</span>
                <span>&rarr;</span>
                <span className="text-success font-medium">Go :{formData.config.backend_port || '?'}</span>
                <span>&rarr;</span>
                <span className="font-medium text-foreground">{streamUpstream?.host || 'upstream'}:{streamUpstream?.port || '?'}</span>
              </div>
            </CardContent>
          </Card>

          {/* Custom Nginx Stream Config */}
          <Card className="shadow-none border-border">
            <CardContent className="p-6 space-y-3">
              <div className="flex items-center justify-between">
                <div>
                  <Label className="font-bold text-muted-foreground">Nginx Stream Config</Label>
                  <p className="text-sm text-muted-foreground mt-0.5">Full stream config template. Engine injects listen port, SSL, and proxy_pass on save. Edit freely.</p>
                </div>
              </div>
              <textarea
                value={formData.config.stream_config || streamTemplate}
                onChange={(e) => updateConfig('stream_config', e.target.value)}
                className="w-full h-72 rounded-lg border border-input bg-muted/30 px-3 py-2.5 text-xs font-mono text-foreground resize-y focus:outline-none focus:ring-2 focus:ring-ring placeholder:text-muted-foreground"
                spellCheck={false}
              />
            </CardContent>
          </Card>
        </div>
      )}

      {/* SSL Certificate */}
      <div className="space-y-3">
        <h2 className="text-sm font-semibold text-foreground">SSL Certificate</h2>
        <Card className="shadow-none border-border">
          <CardContent className="p-6 space-y-4">
            <div className="flex items-center justify-between p-3 bg-muted/50 rounded-lg border border-border">
              <div className="space-y-0.5">
                <Label className="font-bold">Manual Certificate</Label>
                <p className="text-sm text-muted-foreground">Use an existing certificate (e.g. wildcard) instead of requesting a new one</p>
              </div>
              <Switch
                checked={sslMode === 'manual'}
                onCheckedChange={(c) => updateConfig('ssl_mode', c ? 'manual' : 'auto')}
              />
            </div>

            {sslMode === 'manual' && (
              <div className="space-y-2">
                <Label className="font-bold text-muted-foreground">Certificate</Label>
                <select
                  className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-xs font-semibold text-foreground focus:ring-2 focus:ring-ring outline-none"
                  value={formData.config.ssl_cert_domain || ''}
                  onChange={(e) => updateConfig('ssl_cert_domain', e.target.value)}
                >
                  <option value="">Select a certificate</option>
                  {availableCerts.map(cert => (
                    <option key={cert.domain} value={cert.domain}>
                      {cert.domain} ({cert.issuer || 'unknown'}, expires {new Date(cert.expires_at).toLocaleDateString()})
                    </option>
                  ))}
                </select>
                <div className="flex items-start gap-2 p-3 bg-muted/50 rounded-lg border border-border">
                  <ShieldCheck className="w-3.5 h-3.5 text-primary mt-0.5 shrink-0" />
                  <p className="text-sm text-muted-foreground">
                    No new certificate will be requested for this domain. The selected certificate must cover the app domain.
                  </p>
                </div>
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Health Check (HTTP/HTTPS only) */}
      {!isStream && (
      <div className="space-y-3">
        <h2 className="text-sm font-semibold text-foreground">Health Check</h2>
        <Card className="shadow-none border-border">
          <CardContent className="p-6 space-y-4">
            <div className="flex items-center justify-between p-3 bg-muted/50 rounded-lg border border-border">
              <div className="space-y-0.5">
                <Label className="font-bold">Enable Health Check</Label>
                <p className="text-sm text-muted-foreground">Automatically mark unhealthy upstreams out of rotation</p>
              </div>
              <Switch
                checked={formData.config.health_check?.enabled || false}
                onCheckedChange={(c) => updateConfig('health_check', { ...formData.config.health_check, enabled: c })}
              />
            </div>
            {formData.config.health_check?.enabled && (
              <div className="space-y-4 pt-1">
                <div className="space-y-1.5">
                  <Label className="font-bold text-muted-foreground">Health Check Path</Label>
                  <Input
                    value={formData.config.health_check.path}
                    onChange={(e) => updateConfig('health_check', { ...formData.config.health_check, path: e.target.value })}
                    placeholder="/health"
                    className="h-9 text-xs border-input font-mono"
                  />
                  <p className="text-sm text-muted-foreground">Endpoint that returns 2xx when upstream is healthy</p>
                </div>
                <div className="grid grid-cols-2 gap-4">
                  <div className="space-y-1.5">
                    <Label className="font-bold text-muted-foreground">Interval (sec)</Label>
                    <Input
                      type="number"
                      value={formData.config.health_check.interval}
                      onChange={(e) => updateConfig('health_check', { ...formData.config.health_check, interval: parseInt(e.target.value) || 30 })}
                      className="h-9 text-xs border-input font-mono"
                    />
                    <p className="text-sm text-muted-foreground">How often to probe</p>
                  </div>
                  <div className="space-y-1.5">
                    <Label className="font-bold text-muted-foreground">Fail Threshold</Label>
                    <Input
                      type="number"
                      value={formData.config.health_check.threshold}
                      onChange={(e) => updateConfig('health_check', { ...formData.config.health_check, threshold: parseInt(e.target.value) || 3 })}
                      className="h-9 text-xs border-input font-mono"
                    />
                    <p className="text-sm text-muted-foreground">Failures before marking unhealthy</p>
                  </div>
                </div>
              </div>
            )}
          </CardContent>
        </Card>
      </div>
      )}

      {/* HTTPS Redirect (HTTP/HTTPS only) */}
      {!isStream && (
      <div className="space-y-3">
        <h2 className="text-sm font-semibold text-foreground">HTTPS Redirect</h2>
        <Card className="shadow-none border-border">
          <CardContent className="p-6">
            <div className="flex items-center justify-between p-3 bg-muted/50 rounded-lg border border-border">
              <div className="space-y-0.5">
                <Label className="font-bold">Force HTTPS</Label>
                <p className="text-sm text-muted-foreground">Redirect all HTTP requests to HTTPS (301)</p>
              </div>
              <Switch
                checked={formData.config.redirect_https || false}
                onCheckedChange={(c) => updateConfig('redirect_https', c)}
              />
            </div>
            {formData.config.redirect_https && (
              <div className="mt-3 flex items-start gap-2 p-3 bg-muted/50 rounded-lg border border-border">
                <Info className="w-3.5 h-3.5 text-primary mt-0.5 shrink-0" />
                <p className="text-sm text-muted-foreground">
                  Requires a valid SSL certificate for this domain. Configure SSL in the SSL Manager.
                </p>
              </div>
            )}
          </CardContent>
        </Card>
      </div>
      )}
    </div>
  )
}
