package com.lemonfish.mygoolapk;

import android.content.Context;
import android.icu.text.BreakIterator;
import android.icu.util.ULocale;
import android.view.View;

// WordBreakView splits text into words with ICU's dictionary word breaker,
// as the system's text selection does, and reports each word's UTF-16
// range as "start,end;start,end".
public final class WordBreakView extends View {
    public interface OnWordsListener {
        void onWords(String ranges);
    }

    private OnWordsListener listener;
    private String ranges;

    public WordBreakView(Context context) {
        super(context);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    public void setOnWordsListener(OnWordsListener listener) {
        this.listener = listener;
        publish();
    }

    public void setText(String text) {
        BreakIterator words = BreakIterator.getWordInstance(ULocale.SIMPLIFIED_CHINESE);
        words.setText(text);
        StringBuilder out = new StringBuilder();
        int start = words.first();
        for (int end = words.next(); end != BreakIterator.DONE; start = end, end = words.next()) {
            if (words.getRuleStatus() == BreakIterator.WORD_NONE) {
                continue;
            }
            if (out.length() > 0) {
                out.append(';');
            }
            out.append(start).append(',').append(end);
        }
        ranges = out.toString();
        publish();
    }

    private void publish() {
        if (listener != null && ranges != null) {
            listener.onWords(ranges);
        }
    }
}
