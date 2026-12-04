# Invoice number format agreed with finance

A customer invoice number is `HX-` followed by the sequence number padded with
zeros to 7 digits: sequence 42 is `HX-0000042`. Finance's ledger import rejects
any other shape, so do not add the year, a different prefix or a separator.
