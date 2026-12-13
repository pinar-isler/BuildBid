import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { UploadDropzone } from '@/components/UploadDropzone';

describe('UploadDropzone', () => {
  it('rejects unsupported file extensions and calls onValidationError', () => {
    const onFilesChange = vi.fn();
    const onValidationError = vi.fn();

    render(
      <UploadDropzone
        files={[]}
        onFilesChange={onFilesChange}
        onValidationError={onValidationError}
        label="Quotation Files"
      />
    );

    const input = screen.getByLabelText('Quotation Files') as HTMLInputElement;
    const badFile = new File(['malware'], 'payload.exe', { type: 'application/octet-stream' });

    fireEvent.change(input, { target: { files: [badFile] } });

    expect(onFilesChange).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toHaveTextContent(/unsupported format/i);
    expect(onValidationError).toHaveBeenCalled();
  });

  it('rejects empty files and accepts valid CSV files', () => {
    const onFilesChange = vi.fn();
    render(<UploadDropzone files={[]} onFilesChange={onFilesChange} label="BOQ CSV" />);

    const input = screen.getByLabelText('BOQ CSV') as HTMLInputElement;
    const emptyFile = new File([], 'empty.csv', { type: 'text/csv' });
    fireEvent.change(input, { target: { files: [emptyFile] } });
    expect(screen.getByRole('alert')).toHaveTextContent(/empty/i);
    expect(onFilesChange).not.toHaveBeenCalled();

    const goodFile = new File(['code,desc,unit,qty\n01,Concrete,m3,10\n'], 'boq.csv', {
      type: 'text/csv',
    });
    fireEvent.change(input, { target: { files: [goodFile] } });
    expect(onFilesChange).toHaveBeenCalledWith([goodFile]);
  });
});
