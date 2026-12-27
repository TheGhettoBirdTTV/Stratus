package app.strata.android;

import android.content.*;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import java.io.File;
import java.io.FileNotFoundException;

/** Lets another app read exactly one thing, and only when we hand it the link: Strata's own installer. */
public final class ShareProvider extends ContentProvider {
    static final Uri APP = Uri.parse("content://app.strata.share/Strata.apk");

    private File installer() { return new File(getContext().getApplicationInfo().sourceDir); }

    @Override public boolean onCreate() { return true; }
    @Override public String getType(Uri u) { return "application/vnd.android.package-archive"; }

    @Override public Cursor query(Uri u, String[] want, String where, String[] args, String order) {
        if (!APP.equals(u)) return null;
        if (want == null) want = new String[]{OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE};
        MatrixCursor c = new MatrixCursor(want);
        Object[] row = new Object[want.length];
        for (int i = 0; i < want.length; i++) row[i] = want[i].equals(OpenableColumns.DISPLAY_NAME) ? "Strata.apk" : want[i].equals(OpenableColumns.SIZE) ? (Object) installer().length() : null;
        c.addRow(row);
        return c;
    }

    @Override public ParcelFileDescriptor openFile(Uri u, String mode) throws FileNotFoundException {
        if (!APP.equals(u) || !"r".equals(mode)) throw new FileNotFoundException();
        return ParcelFileDescriptor.open(installer(), ParcelFileDescriptor.MODE_READ_ONLY);
    }

    @Override public Uri insert(Uri u, ContentValues v) { throw new UnsupportedOperationException(); }
    @Override public int delete(Uri u, String w, String[] a) { throw new UnsupportedOperationException(); }
    @Override public int update(Uri u, ContentValues v, String w, String[] a) { throw new UnsupportedOperationException(); }
}
