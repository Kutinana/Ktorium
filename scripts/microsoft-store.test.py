import importlib.util
from io import BytesIO
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch
from zipfile import ZipFile


spec = importlib.util.spec_from_file_location('microsoft_store', Path(__file__).with_name('microsoft-store.py'))
store = importlib.util.module_from_spec(spec)
spec.loader.exec_module(store)


class StoreSubmissionTests(unittest.TestCase):
    def setUp(self):
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.package = Path(directory.name) / 'Ktorium-v1.1.0-windows-x64.msix'
        self.write_package('1.1.0.0')
        self.published = {
            'pricing': {'priceId': 'Free'},
            'listings': {'en-us': {'baseListing': {'title': 'Ktorium'}}},
            'applicationPackages': [
                {'architecture': 'X64', 'version': '1.0.0.0', 'fileStatus': 'Uploaded'},
                {'architecture': 'Arm64', 'version': '1.0.0.0', 'fileStatus': 'Uploaded'},
            ],
        }

    def write_package(self, version):
        identity = json.loads((Path(__file__).parent / 'msix' / 'identity.json').read_text())
        with ZipFile(self.package, 'w') as archive:
            archive.writestr('AppxManifest.xml', f'''
                <Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10">
                  <Identity Name="{identity['name']}" Publisher="{identity['publisher']}"
                            ProcessorArchitecture="x64" Version="{version}" />
                </Package>''')

    def test_invalid_store_versions_do_not_write(self):
        with patch.object(store, 'request_microsoft') as api:
            for version in ('0.1.0.0', '1.0.6.1', '1.0.65536.0', '0.1.0-alpha.4'):
                with self.subTest(version=version):
                    self.write_package(version)
                    with self.assertRaises(ValueError):
                        store.publish({}, {}, self.published, self.package)
            api.assert_not_called()

    def test_store_assigned_revision_is_the_same_release(self):
        with patch.object(store, 'request_microsoft') as api:
            self.published['applicationPackages'][0]['version'] = '1.1.0.2'
            store.publish({}, {}, self.published, self.package)
            pending = dict(self.published, id='456', status='Certification')
            store.publish({}, pending, self.published, self.package)
            api.assert_not_called()

    def test_updates_x64_only_and_commits_after_upload(self):
        self.package = self.package.with_name('Ktorium-v0.1.0-alpha.4-windows-x64.msix')
        self.write_package('1.0.6.0')
        self.published['applicationPackages'][0]['version'] = '0.1.0.0'
        new_submission = {**self.published, 'id': '123', 'status': 'PendingCommit',
                          'fileUploadUrl': 'https://example.blob.core.windows.net/container/blob?sig=test'}
        with patch.object(store, 'request_microsoft', side_effect=[new_submission, {}, None,
                                                                  {'status': 'CommitStarted'}]) as api:
            store.publish({}, {}, self.published, self.package)

        requests = [call.args[0] for call in api.call_args_list]
        self.assertEqual([request.get_method() for request in requests], ['POST', 'PUT', 'PUT', 'POST'])
        update = json.loads(requests[1].data)
        self.assertEqual(update['pricing'], self.published['pricing'])
        self.assertEqual(update['listings'], self.published['listings'])
        self.assertEqual([package['fileStatus'] for package in update['applicationPackages']],
                         ['PendingDelete', 'Uploaded', 'PendingUpload'])
        self.assertNotIn('fileUploadUrl', update)
        with ZipFile(BytesIO(requests[2].data)) as upload:
            self.assertEqual(upload.read(self.package.name), self.package.read_bytes())
        self.assertTrue(requests[3].full_url.endswith('/submissions/123/commit'))

    def test_pending_submission_and_nonincreasing_versions_do_not_write(self):
        with patch.object(store, 'request_microsoft') as api:
            with self.assertRaisesRegex(ValueError, 'already has submission'):
                store.publish({}, {'id': '456'}, self.published, self.package)
            in_review = {'id': '456', 'status': 'Certification', 'applicationPackages': [
                {'architecture': 'X64', 'version': '1.1.0.0'},
            ]}
            store.publish({}, in_review, self.published, self.package)
            self.published['applicationPackages'][0]['version'] = '1.1.0.0'
            store.publish({}, {}, self.published, self.package)
            self.published['applicationPackages'][0]['version'] = '1.2.0.0'
            with self.assertRaisesRegex(ValueError, 'older than'):
                store.publish({}, {}, self.published, self.package)
            api.assert_not_called()

    def test_unrecognized_price_does_not_write(self):
        self.published['pricing']['priceId'] = 'Base'
        with patch.object(store, 'request_microsoft') as api:
            with self.assertRaisesRegex(ValueError, 'price tier'):
                store.publish({}, {}, self.published, self.package)
            api.assert_not_called()


if __name__ == '__main__':
    unittest.main()
