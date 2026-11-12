ALTER TABLE campus_chunks
    DROP FOREIGN KEY fk_campus_chunks_document_department,
    ADD CONSTRAINT fk_campus_chunks_document_department_cascade
        FOREIGN KEY (document_id, department_id)
        REFERENCES campus_documents(id, department_id)
        ON UPDATE CASCADE ON DELETE RESTRICT;
