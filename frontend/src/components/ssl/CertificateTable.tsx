import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog';
import { useSSLActions } from '@/hooks/ssl/useSSLActions';
import { useToast } from '@/components/ui/toast';
import { RefreshCw, CheckCircle, AlertTriangle, XCircle, Eye, Trash2, AlertCircle, Play } from 'lucide-react';
import { CertificateDetailsDialog } from '@/components/ssl/CertificateDetailsDialog';
import type { Certificate } from '@/lib/api-client';

interface CertificateTableProps {
  certificates: Certificate[];
  onRefresh: () => void;
  onDelete?: (domains: string[]) => void;
  onUpdate?: (domain: string, updates: Partial<Certificate>) => void;
}

export const CertificateTable = ({ certificates, onRefresh, onDelete, onUpdate }: CertificateTableProps) => {
  const { renewCertificate, toggleAutoRenew, deleteCertificate, bulkDeleteCertificates, issueWildcard, loading } = useSSLActions();
  const { addToast } = useToast();
  const [selectedCert, setSelectedCert] = useState<Certificate | null>(null);
  const [detailsOpen, setDetailsOpen] = useState(false);
  const [selectedDomains, setSelectedDomains] = useState<Set<string>>(new Set());
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null);
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false);

  const handleRenew = async (domain: string) => {
    try {
      await renewCertificate(domain);
      addToast('Certificate renewal initiated', 'success');
      if (onUpdate) {
        onUpdate(domain, { last_renew_status: 'pending' });
      }
    } catch (err: any) {
      addToast(err?.message || 'Renew failed', 'error');
    }
  };

  const handleBulkRenew = async () => {
    const domains = Array.from(selectedDomains);
    for (const domain of domains) {
      await handleRenew(domain);
    }
    onRefresh?.();
  };

  const handleToggleAutoRenew = async (domain: string, enabled: boolean) => {
    try {
      await toggleAutoRenew(domain, enabled);
      addToast(enabled ? 'Auto-renew enabled' : 'Auto-renew disabled', 'success');
      if (onUpdate) {
        onUpdate(domain, { auto_renew: enabled });
      } else {
        onRefresh();
      }
    } catch (err: any) {
      addToast(err?.message || 'Toggle auto-renew failed', 'error');
    }
  };

  const handleViewDetails = (cert: Certificate) => {
    setSelectedCert(cert);
    setDetailsOpen(true);
  };

  const handleDeleteConfirm = async () => {
    if (!deleteTarget) return;
    try {
      await deleteCertificate(deleteTarget);
      addToast('Certificate deleted', 'success');
      if (onDelete) {
        onDelete([deleteTarget]);
      } else {
        onRefresh();
      }
    } catch (err: any) {
      addToast(err?.message || 'Delete failed', 'error');
    } finally {
      setDeleteTarget(null);
    }
  };

  const handleBulkDeleteConfirm = async () => {
    try {
      const domainsToDelete = Array.from(selectedDomains);
      await bulkDeleteCertificates(domainsToDelete);
      addToast('Certificates deleted', 'success');
      setSelectedDomains(new Set());
      if (onDelete) {
        onDelete(domainsToDelete);
      } else {
        onRefresh();
      }
    } catch (err: any) {
      addToast(err?.message || 'Bulk delete failed', 'error');
    } finally {
      setBulkDeleteOpen(false);
    }
  };

  const handleRetryWildcard = async (domain: string) => {
    try {
      await issueWildcard(domain);
      addToast('Wildcard certificate retry initiated', 'success');
      onRefresh();
    } catch (err: any) {
      addToast(err?.message || 'Retry failed', 'error');
    }
  };

  const toggleSelectDomain = (domain: string) => {
    const newSelected = new Set(selectedDomains);
    if (newSelected.has(domain)) {
      newSelected.delete(domain);
    } else {
      newSelected.add(domain);
    }
    setSelectedDomains(newSelected);
  };

  const toggleSelectAll = () => {
    if (selectedDomains.size === certificates.length) {
      setSelectedDomains(new Set());
    } else {
      setSelectedDomains(new Set(certificates.map(c => c.domain)));
    }
  };

  const getStatusLabel = (cert: Certificate) => {
    if (cert.wildcard_enabled) {
      const method = cert.wildcard_method === 'dns' ? 'DNS' : 'Persist';
      if (cert.wildcard_status === 'active') {
        return <span className="text-xs text-violet">{method} Active</span>;
      }
      if (cert.wildcard_status === 'issuing') {
        return <span className="text-xs text-primary">{method} Issuing</span>;
      }
      if (cert.wildcard_status === 'txt_pending' || cert.wildcard_status === 'pending') {
        return <span className="text-xs text-warning">{method} Pending</span>;
      }
      if (cert.wildcard_status === 'dns_verified') {
        return <span className="text-xs text-primary">{method} Verified</span>;
      }
      if (cert.wildcard_status === 'failed') {
        return <span className="text-xs text-danger">{method} Failed</span>;
      }
    }
    if (cert.status === 'expired') {
      return <span className="text-xs text-danger">Expired</span>;
    }
    if (cert.is_expiring_soon) {
      return <span className="text-xs text-warning">Expiring Soon</span>;
    }
    if (cert.status === 'valid') {
      return <span className="text-xs text-success">Valid</span>;
    }
    return <span className="text-xs text-muted-foreground">{cert.status}</span>;
  };

  const getStatusIcon = (status: string, isExpiringSoon: boolean) => {
    if (status === 'expired') {
      return <XCircle className="w-3.5 h-3.5 text-danger" />;
    }
    if (isExpiringSoon) {
      return <AlertTriangle className="w-3.5 h-3.5 text-warning" />;
    }
    if (status === 'valid') {
      return <CheckCircle className="w-3.5 h-3.5 text-success" />;
    }
    return null;
  };

  const formatDate = (dateStr: string) => {
    return new Date(dateStr).toLocaleDateString('en-US', {
      year: 'numeric',
      month: 'short',
      day: 'numeric',
    });
  };

  return (
    <>
      {selectedDomains.size > 0 && (
        <div className="mb-4 flex items-center justify-between p-3 bg-muted rounded-lg">
          <span className="text-sm font-medium">
            {selectedDomains.size} certificate(s) selected
          </span>
          <div className="flex gap-2">
            <Button
              size="sm"
              variant="outline"
              onClick={handleBulkRenew}
              disabled={loading}
            >
              <RefreshCw className="w-4 h-4 mr-2" />
              Renew Selected
            </Button>
            <Button
              size="sm"
              variant="destructive"
              onClick={() => setBulkDeleteOpen(true)}
              disabled={loading}
            >
              <Trash2 className="w-4 h-4 mr-2" />
              Delete Selected
            </Button>
          </div>
        </div>
      )}

      <div className="overflow-x-auto scrollbar-thin">
        <table className="w-full min-w-200">
          <thead className="sticky top-0 z-10 bg-muted border-b border-border">
            <tr className="text-left">
              <th className="px-6 py-3.5 text-xs font-semibold text-muted-foreground align-middle w-12">
                <input
                  type="checkbox"
                  checked={selectedDomains.size === certificates.length && certificates.length > 0}
                  onChange={toggleSelectAll}
                  className="rounded"
                />
              </th>
              <th className="px-6 py-3.5 text-xs font-semibold text-muted-foreground align-middle">Domain</th>
              <th className="px-6 py-3.5 text-xs font-semibold text-muted-foreground align-middle">Status</th>
              <th className="px-6 py-3.5 text-xs font-semibold text-muted-foreground align-middle w-40">Issuer</th>
              <th className="px-6 py-3.5 text-xs font-semibold text-muted-foreground align-middle">Expires</th>
              <th className="px-6 py-3.5 text-xs font-semibold text-muted-foreground align-middle">Days Left</th>
              <th className="px-6 py-3.5 text-xs font-semibold text-muted-foreground align-middle min-w-30">Auto Renew</th>
              <th className="px-6 py-3.5 text-xs font-semibold text-muted-foreground align-middle">Actions</th>
            </tr>
          </thead>
          <tbody>
            {certificates.length === 0 ? (
              <tr>
                <td colSpan={8} className="py-8 text-center text-muted-foreground">
                  No certificates found
                </td>
              </tr>
            ) : (
              certificates.map((cert) => (
                <tr key={cert.domain} className="border-b hover:bg-muted/50">
                  <td className="px-6 py-3.5">
                    <input
                      type="checkbox"
                      checked={selectedDomains.has(cert.domain)}
                      onChange={() => toggleSelectDomain(cert.domain)}
                      className="rounded"
                    />
                  </td>
                  <td className="px-6 py-3.5">
                    <div className="flex items-center gap-2">
                      {getStatusIcon(cert.status, cert.is_expiring_soon)}
                      <span className="font-medium whitespace-nowrap">{cert.domain}</span>
                    </div>
                  </td>
                  <td className="px-6 py-3.5">
                    {getStatusLabel(cert)}
                  </td>
                  <td className="px-6 py-3.5 text-xs w-40">
                    <div className="truncate w-35" title={cert.issuer}>{cert.issuer}</div>
                  </td>
                  <td className="px-6 py-3.5 text-xs whitespace-nowrap">{formatDate(cert.expires_at)}</td>
                  <td className="px-6 py-3.5">
                    <span
                      className={`text-xs font-medium whitespace-nowrap ${
                        cert.days_until_expiry < 0
                          ? 'text-danger'
                          : cert.days_until_expiry < 30
                          ? 'text-warning'
                          : 'text-success'
                      }`}
                    >
                      {cert.days_until_expiry < 0
                        ? 'Expired'
                        : `${cert.days_until_expiry} days`}
                    </span>
                  </td>
                  <td className="px-6 py-3.5">
                    <Switch
                      checked={cert.auto_renew}
                      onCheckedChange={(checked) => handleToggleAutoRenew(cert.domain, checked)}
                      disabled={loading}
                    />
                  </td>
                  <td className="px-6 py-3.5">
                    <div className="flex items-center gap-2 whitespace-nowrap">
                      {cert.wildcard_enabled && (cert.wildcard_status === 'failed' || cert.wildcard_status === 'txt_pending' || cert.wildcard_status === 'pending') && (
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() => handleRetryWildcard(cert.domain)}
                          disabled={loading}
                        >
                          <Play className="w-4 h-4 mr-1" />
                          Try
                        </Button>
                      )}
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => handleRenew(cert.domain)}
                        disabled={loading}
                      >
                        <RefreshCw className="w-4 h-4 mr-1" />
                        Renew
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => handleViewDetails(cert)}
                      >
                        <Eye className="w-4 h-4" />
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => setDeleteTarget(cert.domain)}
                        disabled={loading}
                      >
                        <Trash2 className="w-4 h-4 text-danger" />
                      </Button>
                    </div>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {selectedCert && (
        <CertificateDetailsDialog
          certificate={selectedCert}
          open={detailsOpen}
          onOpenChange={setDetailsOpen}
          onRefresh={onRefresh}
        />
      )}

      <Dialog open={!!deleteTarget} onOpenChange={(open) => { if (!open) setDeleteTarget(null); }}>
        <DialogContent className="max-w-md p-0 overflow-hidden border-none">
          <DialogHeader className="px-6 py-5 bg-muted border-b border-border">
            <div className="flex items-center gap-3 text-foreground">
              <div className="w-8 h-8 rounded-full bg-muted flex items-center justify-center">
                <AlertCircle className="w-5 h-5 text-muted-foreground" />
              </div>
              <DialogTitle className="text-lg font-bold">Delete Certificate</DialogTitle>
            </div>
          </DialogHeader>
          <div className="px-8 py-6">
            <p className="text-sm text-foreground leading-relaxed">
              Are you sure you want to delete the certificate for <span className="font-medium">{deleteTarget}</span>? This action cannot be undone.
            </p>
          </div>
          <DialogFooter className="px-6 py-4 bg-muted/30 border-t border-border">
            <Button
              variant="ghost"
              className="text-muted-foreground font-medium"
              onClick={() => setDeleteTarget(null)}
            >
              Cancel
            </Button>
            <Button
              className="bg-destructive hover:bg-destructive/90 text-destructive-foreground shadow-none px-6 font-medium"
              onClick={handleDeleteConfirm}
              disabled={loading}
            >
              Confirm Delete
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={bulkDeleteOpen} onOpenChange={setBulkDeleteOpen}>
        <DialogContent className="max-w-md p-0 overflow-hidden border-none">
          <DialogHeader className="px-6 py-5 bg-muted border-b border-border">
            <div className="flex items-center gap-3 text-foreground">
              <div className="w-8 h-8 rounded-full bg-muted flex items-center justify-center">
                <AlertCircle className="w-5 h-5 text-muted-foreground" />
              </div>
              <DialogTitle className="text-lg font-bold">Delete Certificates</DialogTitle>
            </div>
          </DialogHeader>
          <div className="px-8 py-6">
            <p className="text-sm text-foreground leading-relaxed">
              Are you sure you want to delete <span className="font-medium">{selectedDomains.size} certificate(s)</span>? This action cannot be undone.
            </p>
          </div>
          <DialogFooter className="px-6 py-4 bg-muted/30 border-t border-border">
            <Button
              variant="ghost"
              className="text-muted-foreground font-medium"
              onClick={() => setBulkDeleteOpen(false)}
            >
              Cancel
            </Button>
            <Button
              className="bg-destructive hover:bg-destructive/90 text-destructive-foreground shadow-none px-6 font-medium"
              onClick={handleBulkDeleteConfirm}
              disabled={loading}
            >
              Confirm Delete
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
};
